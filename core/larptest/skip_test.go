package larptest

import (
	"fmt"
	"testing"
)

func TestSkipMissing(t *testing.T) {
	t.Run("local", func(t *testing.T) {
		t.Setenv(CIEnv, "")
		ft := &skipTB{TB: t}
		func() {
			defer func() { _ = recover() }()
			SkipMissing(ft, "no git")
		}()
		if !ft.skipped || ft.failed {
			t.Errorf("skipped %v failed %v", ft.skipped, ft.failed)
		}
	})
	t.Run("ci", func(t *testing.T) {
		t.Setenv(CIEnv, "1")
		ft := &skipTB{TB: t}
		func() {
			defer func() { _ = recover() }()
			SkipMissing(ft, "no git")
		}()
		if ft.skipped || !ft.failed || ft.msg != "no git (required when LARP_CI is set)" {
			t.Errorf("skipped %v failed %v msg %q", ft.skipped, ft.failed, ft.msg)
		}
	})
}

// skipTB records Skip and Fatal instead of stopping the test.
type skipTB struct {
	testing.TB
	skipped, failed bool
	msg             string
}

func (f *skipTB) Helper() {}
func (f *skipTB) Skip(args ...any) {
	f.skipped = true
	panic("skip")
}

func (f *skipTB) Fatalf(format string, args ...any) {
	f.failed, f.msg = true, fmt.Sprintf(format, args...)
	panic("fatal")
}
