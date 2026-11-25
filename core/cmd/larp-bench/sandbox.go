package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv/docker"
)

// defaultImage is the Go image the sandbox runs. It matches core/go.mod.
const defaultImage = "golang:1.27.4"

// sandbox says where the agent works and where answers are marked. An empty image means
// this machine, which is only safe for the scripted fake models.
type sandbox struct{ image string }

func (s sandbox) String() string {
	if s.image == "" {
		return "none"
	}
	return "docker " + s.image
}

// place is a folder where marking commands run: on this machine or in a container.
type place struct {
	dir   string                                                    // the folder, as the commands see it
	run   func(ctx context.Context, args ...string) ([]byte, error) // runs a command in dir
	alive func(ctx context.Context) bool                            // whether the place still works
	close func()
}

// open makes hostDir available for commands. In Docker it appears as mountAt.
func (s sandbox) open(ctx context.Context, hostDir, mountAt string) (*place, error) {
	if s.image == "" {
		return &place{
			dir: hostDir,
			run: func(ctx context.Context, args ...string) ([]byte, error) {
				cmd := exec.CommandContext(ctx, args[0], args[1:]...)
				cmd.Dir = hostDir
				cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
				return cmd.CombinedOutput()
			},
			alive: func(context.Context) bool { return true },
			close: func() {},
		}, nil
	}
	name, err := startContainer(ctx, s.image, hostDir, mountAt)
	if err != nil {
		return nil, err
	}
	return &place{
		dir: mountAt,
		run: func(ctx context.Context, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, "docker", append([]string{"exec", "-w", mountAt, name}, args...)...).CombinedOutput()
		},
		alive: func(ctx context.Context) bool {
			return exec.CommandContext(ctx, "docker", "exec", name, "true").Run() == nil
		},
		close: func() { removeContainer(name) },
	}, nil
}

// join builds a path inside the place.
func (p *place) join(name string) string {
	if strings.HasPrefix(p.dir, "/") {
		return path.Join(p.dir, name)
	}
	return filepath.Join(p.dir, name)
}

// containerArgs locks the container down: no network, a read-only system, limited memory,
// processes and CPU, no extra privileges, and only hostDir shared, at mountAt.
func containerArgs(name, image, hostDir, mountAt string) []string {
	args := []string{
		"run", "-d", "--rm", "--name", name,
		"--network", "none",
		"--read-only", "--tmpfs", "/tmp:rw,exec,size=1g",
		"--memory", "2g", "--cpus", "2", "--pids-limit", "512",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--mount", "type=bind,src=" + hostDir + ",dst=" + mountAt,
		"-e", "HOME=/tmp", "-e", "GOCACHE=/tmp/gocache", "-e", "GOPATH=/tmp/go",
		"-e", "GOTOOLCHAIN=local", "-e", "GOPROXY=off", "-e", "GOWORK=off",
		"-w", mountAt,
	}
	if runtime.GOOS != "windows" {
		// Files the container creates must stay removable by this user.
		args = append(args, "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()))
	}
	return append(args, image, "sleep", "infinity")
}

func startContainer(ctx context.Context, image, hostDir, mountAt string) (string, error) {
	name := "larp-bench-" + strings.ToLower(rand.Text()[:16])
	out, err := exec.CommandContext(ctx, "docker", containerArgs(name, image, hostDir, mountAt)...).CombinedOutput()
	if err != nil {
		removeContainer(name)
		return "", fmt.Errorf("cannot start the sandbox (is Docker running, and is %s downloaded?): %s",
			image, strings.TrimSpace(string(out)))
	}
	return name, nil
}

func removeContainer(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "docker", "rm", "-f", name).Run()
}

// agentPlace is where the agent works on dir: its env and how to clean up. The agent gets every
// built-in tool either way. Without Docker the task folder refuses commands, so bash fails there;
// in Docker the container holds nothing but the task, so the agent may run commands.
func (s sandbox) agentPlace(ctx context.Context, dir string) (contract.ExecEnv, func(), error) {
	if s.image == "" {
		env, err := newTaskFolder(ctx, dir)
		if err != nil {
			return nil, nil, err
		}
		return env, func() {}, nil
	}
	name, err := startContainer(ctx, s.image, dir, "/task")
	if err != nil {
		return nil, nil, err
	}
	env, err := docker.New(ctx, name, "/task")
	if err != nil {
		removeContainer(name)
		return nil, nil, err
	}
	return env, func() { removeContainer(name) }, nil
}
