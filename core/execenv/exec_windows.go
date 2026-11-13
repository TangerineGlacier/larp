//go:build windows

package execenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/TangerineGlacier/larp/core/contract"
)

// jobBasicAccounting mirrors JOBOBJECT_BASIC_ACCOUNTING_INFORMATION (not in x/sys).
type jobBasicAccounting struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

// procTree tracks a command's processes with a Job Object, which the kernel uses to kill
// the whole tree at once. Kill-on-close is deliberately not set: background processes
// that outlive a normally exiting command keep running, as on Unix.
type procTree struct {
	job windows.Handle
	err error
	// killed is set when we terminated the job. TerminateJobObject gives every process the
	// exit code we pass, which is not a real exit code, so Exec reports -1 as on Unix.
	killed atomic.Bool
}

func prepareTree(cmd *exec.Cmd, spec contract.ExecSpec) *procTree {
	attr := &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	if spec.Shell != "" && isCmdExe(cmd.Path) {
		// cmd.exe parses its command line itself; pass it verbatim instead of letting Go
		// quote each argument.
		attr.CmdLine = `cmd.exe /d /s /c "` + spec.Shell + `"`
	}
	cmd.SysProcAttr = attr
	job, err := windows.CreateJobObject(nil, nil)
	return &procTree{job: job, err: err}
}

func isCmdExe(path string) bool {
	return strings.EqualFold(filepath.Base(path), "cmd.exe")
}

func (t *procTree) attach(p *os.Process) error {
	if t.err != nil {
		return t.err
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(p.Pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h) //nolint:errcheck
	return windows.AssignProcessToJobObject(t.job, h)
}

func (t *procTree) terminate() {
	if t.job != 0 {
		t.killed.Store(true)
		_ = windows.TerminateJobObject(t.job, 1)
	}
}

// wasKilled reports whether the job was terminated by us.
func (t *procTree) wasKilled() bool { return t.killed.Load() }

// kill terminates every process of the job immediately.
func (t *procTree) kill() { t.terminate() }

// reap waits until no process of the job is active, terminating again if needed.
func (t *procTree) reap(grace time.Duration) {
	if t.job == 0 {
		return
	}
	deadline := time.Now().Add(grace)
	for t.active() > 0 {
		if time.Now().After(deadline) {
			t.killed.Store(true)
			_ = windows.TerminateJobObject(t.job, 1)
			deadline = time.Now().Add(time.Second)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (t *procTree) active() uint32 {
	var info jobBasicAccounting
	err := windows.QueryInformationJobObject(t.job, windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
	if err != nil {
		return 0
	}
	return info.ActiveProcesses
}

func (t *procTree) release() {
	if t.job != 0 {
		_ = windows.CloseHandle(t.job)
		t.job = 0
	}
}

func signalName(*os.ProcessState) string { return "" }

// shellCommand prefers Git Bash, so commands behave as on Unix; otherwise cmd.exe.
func shellCommand(cmd string) (string, []string) {
	if bash := gitBash(); bash != "" {
		return bash, []string{"-c", cmd}
	}
	return "cmd.exe", []string{"/d", "/s", "/c", cmd}
}

// gitBash finds Git for Windows' bash. The bash.exe in System32 is WSL's launcher, not a
// usable shell for Windows paths, so it is skipped.
func gitBash() string {
	sysRoot := strings.ToLower(os.Getenv("SystemRoot"))
	if p, err := exec.LookPath("bash.exe"); err == nil && (sysRoot == "" || !strings.HasPrefix(strings.ToLower(p), sysRoot)) {
		return p
	}
	for _, env := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)"} {
		if dir := os.Getenv(env); dir != "" {
			p := filepath.Join(dir, "Git", "bin", "bash.exe")
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p
			}
		}
	}
	return ""
}
