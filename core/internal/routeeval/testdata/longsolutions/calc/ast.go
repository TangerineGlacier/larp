package calc

import (
	"errors"
	"fmt"
	"math"
)

// node is an expression tree node.
type node interface {
	eval(vars map[string]float64) (float64, error)
	String() string
}

type numberNode struct{ v float64 }

func (n numberNode) eval(map[string]float64) (float64, error) { return n.v, nil }
func (n numberNode) String() string                           { return fmt.Sprint(n.v) }

type varNode struct{ name string }

func (n varNode) String() string { return n.name }

func (n varNode) eval(vars map[string]float64) (float64, error) {
	v, ok := vars[n.name]
	if !ok {
		return 0, fmt.Errorf("%s: %w", n.name, ErrUnknownVariable)
	}
	return v, nil
}

type negNode struct{ x node }

func (n negNode) String() string { return "-" + n.x.String() }

func (n negNode) eval(vars map[string]float64) (float64, error) {
	v, err := n.x.eval(vars)
	return -v, err
}

type callNode struct {
	name string
	args []node
}

func (n callNode) String() string { return n.name + "(...)" }

func (n callNode) eval(vars map[string]float64) (float64, error) {
	var arity func(int) bool
	switch n.name {
	case "min", "max":
		arity = func(k int) bool { return k >= 1 }
	case "abs", "sqrt":
		arity = func(k int) bool { return k == 1 }
	default:
		return 0, fmt.Errorf("%s: %w", n.name, ErrUnknownFunction)
	}
	if !arity(len(n.args)) {
		return 0, fmt.Errorf("%s with %d arguments: %w", n.name, len(n.args), ErrArity)
	}
	vals := make([]float64, len(n.args))
	for i, a := range n.args {
		v, err := a.eval(vars)
		if err != nil {
			return 0, err
		}
		vals[i] = v
	}
	switch n.name {
	case "min", "max":
		out := vals[0]
		for _, v := range vals[1:] {
			if (n.name == "min") == (v < out) {
				out = v
			}
		}
		return out, nil
	case "abs":
		return math.Abs(vals[0]), nil
	}
	return math.Sqrt(vals[0]), nil
}

type binaryNode struct {
	op          string
	left, right node
}

func (n binaryNode) String() string {
	return "(" + n.left.String() + " " + n.op + " " + n.right.String() + ")"
}

func (n binaryNode) eval(vars map[string]float64) (float64, error) {
	l, err := n.left.eval(vars)
	if err != nil {
		return 0, err
	}
	r, err := n.right.eval(vars)
	if err != nil {
		return 0, err
	}
	switch n.op {
	case "+":
		return l + r, nil
	case "-":
		return l - r, nil
	case "*":
		return l * r, nil
	case "/", "%":
		if r == 0 {
			return 0, ErrDivisionByZero
		}
		if n.op == "%" {
			return math.Mod(l, r), nil
		}
		return l / r, nil
	}
	return 0, fmt.Errorf("unknown operator %q", n.op)
}

// Errors of evaluation; match them with errors.Is.
var (
	// ErrDivisionByZero is returned for a division or remainder by zero.
	ErrDivisionByZero = errors.New("division by zero")
	// ErrUnknownVariable is returned for a name with no value.
	ErrUnknownVariable = errors.New("unknown variable")
	// ErrUnknownFunction is returned for a call of an unknown function.
	ErrUnknownFunction = errors.New("unknown function")
	// ErrArity is returned for a call with the wrong number of arguments.
	ErrArity = errors.New("wrong number of arguments")
)

// SyntaxError is an expression that cannot be parsed. Pos is the byte offset of the problem.
type SyntaxError struct {
	Pos int
	Msg string
}

func (e *SyntaxError) Error() string { return fmt.Sprintf("syntax error at %d: %s", e.Pos, e.Msg) }
