package larptest

import "testing"

func TestMain(m *testing.M) { VerifyNoLeaks(m) }

func TestCheckNoLeaksPassesWhenGoroutinesFinish(t *testing.T) {
	CheckNoLeaks(t)
	done := make(chan struct{})
	go func() { close(done) }()
	<-done
}

// fakeTB records failures instead of failing the real test.
type fakeTB struct {
	testing.TB
	cleanups []func()
	failed   bool
}

func (f *fakeTB) Helper()               {}
func (f *fakeTB) Cleanup(fn func())     { f.cleanups = append(f.cleanups, fn) }
func (f *fakeTB) Error(...any)          { f.failed = true }
func (f *fakeTB) Errorf(string, ...any) { f.failed = true }
func (f *fakeTB) Fatal(...any)          { f.failed = true }
func (f *fakeTB) Fatalf(string, ...any) { f.failed = true }

func TestCheckNoLeaksDetectsLeak(t *testing.T) {
	ft := &fakeTB{TB: t}
	CheckNoLeaks(ft)
	stop := make(chan struct{})
	go func() { <-stop }()
	for _, fn := range ft.cleanups {
		fn()
	}
	close(stop)
	if !ft.failed {
		t.Fatal("CheckNoLeaks did not report a goroutine that was still running")
	}
	// goleak.VerifyTestMain retries, so the goroutine has time to exit before the final check.
}
