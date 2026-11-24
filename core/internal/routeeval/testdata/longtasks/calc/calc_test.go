package calc

import (
	"errors"
	"testing"
)

func TestEval(t *testing.T) {
	for _, c := range []struct {
		in   string
		want float64
	}{
		{"1 + 2", 3},
		{"2 * 3 + 4", 10},
		{"2 * (3 + 4)", 14},
		{"10 / 4", 2.5},
		{"1.5e2 + 0.5", 150.5},
		{"10 - 3 - 2", 5},
		{"1 - 2 + 3", 2},
		{"100 / 10 / 5", 2},
	} {
		got, err := Eval(c.in)
		if err != nil || got != c.want {
			t.Errorf("Eval(%q) = %v, %v; want %v", c.in, got, err, c.want)
		}
	}
}

func TestEvalErrors(t *testing.T) {
	if _, err := Eval("1 / (2 - 2)"); !errors.Is(err, ErrDivisionByZero) {
		t.Errorf("division by zero: %v", err)
	}
	var se *SyntaxError
	for _, in := range []string{"1 +", "(1 + 2", "1 2", "1 $ 2", ""} {
		if _, err := Eval(in); !errors.As(err, &se) {
			t.Errorf("Eval(%q): %v, want a SyntaxError", in, err)
		}
	}
}
