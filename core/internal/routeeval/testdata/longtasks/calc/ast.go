package calc

import (
	"errors"
	"fmt"
)

// node is an expression tree node.
type node interface {
	eval() (float64, error)
	String() string
}

type numberNode struct{ v float64 }

func (n numberNode) eval() (float64, error) { return n.v, nil }
func (n numberNode) String() string         { return fmt.Sprint(n.v) }

type binaryNode struct {
	op          string
	left, right node
}

func (n binaryNode) String() string {
	return "(" + n.left.String() + " " + n.op + " " + n.right.String() + ")"
}

func (n binaryNode) eval() (float64, error) {
	l, err := n.left.eval()
	if err != nil {
		return 0, err
	}
	r, err := n.right.eval()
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
	case "/":
		if r == 0 {
			return 0, ErrDivisionByZero
		}
		return l / r, nil
	}
	return 0, fmt.Errorf("unknown operator %q", n.op)
}

// Errors of evaluation; match them with errors.Is.
var (
	// ErrDivisionByZero is returned for a division by zero.
	ErrDivisionByZero = errors.New("division by zero")
)

// SyntaxError is an expression that cannot be parsed. Pos is the byte offset of the problem.
type SyntaxError struct {
	Pos int
	Msg string
}

func (e *SyntaxError) Error() string { return fmt.Sprintf("syntax error at %d: %s", e.Pos, e.Msg) }
