package calc

import (
	"errors"
	"testing"
)

func TestAcceptance(t *testing.T) {
	vars := map[string]float64{"x": 3, "rate_2": 0.5, "big": 100}
	for _, c := range []struct {
		in   string
		want float64
	}{
		{"10 - 3 - 2", 5},
		{"7 % 3", 1},
		{"2 * 7 % 4", 2},
		{"20 % 6 % 4", 2},
		{"-3 + 5", 2},
		{"2 * -(1 + 2)", -6},
		{"--4", 4},
		{"-2 * 3", -6},
		{"x * 2", 6},
		{"big * rate_2 - x", 47},
		{"-x", -3},
		{"min(4, 2, 8)", 2},
		{"max(x, 1 + 1)", 3},
		{"abs(-5) + sqrt(16)", 9},
		{"max(min(1, 2), abs(-(3)))", 3},
		{"min(7)", 7},
	} {
		got, err := EvalWith(c.in, vars)
		if err != nil || got != c.want {
			t.Errorf("EvalWith(%q) = %v, %v; want %v", c.in, got, err, c.want)
		}
	}
	if got, err := Eval("-1 - -1"); err != nil || got != 0 {
		t.Errorf("Eval(-1 - -1) = %v, %v", got, err)
	}
	for in, want := range map[string]error{
		"5 % 0":      ErrDivisionByZero,
		"y + 1":      ErrUnknownVariable,
		"floor(2.5)": ErrUnknownFunction,
		"abs(1, 2)":  ErrArity,
		"sqrt()":     ErrArity,
		"min()":      ErrArity,
		"x":          ErrUnknownVariable, // Eval has no variables
	} {
		var err error
		if in == "x" {
			_, err = Eval(in)
		} else {
			_, err = EvalWith(in, vars)
		}
		if !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", in, err, want)
		}
	}
	var se *SyntaxError
	for _, in := range []string{"1 +", "min(1,", "max 1", "2 $ 3"} {
		if _, err := EvalWith(in, vars); !errors.As(err, &se) {
			t.Errorf("%q: %v, want a SyntaxError", in, err)
		}
	}
}
