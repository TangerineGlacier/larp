// Package calc evaluates arithmetic expressions: numbers, + - * /, and parentheses.
package calc

import "fmt"

// parser is a recursive-descent parser over the tokens of one expression.
//
//	expr   = term { ("+" | "-") term }
//	term   = factor { ("*" | "/") factor }
//	factor = number | "(" expr ")"
type parser struct {
	toks []token
	i    int
}

func (p *parser) peek() token { return p.toks[p.i] }

func (p *parser) next() token {
	t := p.toks[p.i]
	if t.kind != tokEOF {
		p.i++
	}
	return t
}

func (p *parser) expect(k tokenKind) (token, error) {
	t := p.next()
	if t.kind != k {
		return t, &SyntaxError{Pos: t.pos, Msg: fmt.Sprintf("expected %s, found %s", k, t.kind)}
	}
	return t, nil
}

func (p *parser) expr() (node, error) {
	left, err := p.term()
	if err != nil {
		return nil, err
	}
	for {
		t := p.peek()
		if t.kind != tokOp || (t.text != "+" && t.text != "-") {
			return left, nil
		}
		p.next()
		right, err := p.term()
		if err != nil {
			return nil, err
		}
		left = binaryNode{op: t.text, left: left, right: right}
	}
}

func (p *parser) term() (node, error) {
	left, err := p.factor()
	if err != nil {
		return nil, err
	}
	for {
		t := p.peek()
		if t.kind != tokOp || (t.text != "*" && t.text != "/" && t.text != "%") {
			return left, nil
		}
		p.next()
		right, err := p.factor()
		if err != nil {
			return nil, err
		}
		left = binaryNode{op: t.text, left: left, right: right}
	}
}

func (p *parser) factor() (node, error) {
	t := p.next()
	switch t.kind {
	case tokNumber:
		return numberNode{v: t.num}, nil
	case tokOp:
		if t.text == "-" {
			x, err := p.factor()
			if err != nil {
				return nil, err
			}
			return negNode{x: x}, nil
		}
	case tokIdent:
		if p.peek().kind != tokLParen {
			return varNode{name: t.text}, nil
		}
		p.next()
		var args []node
		if p.peek().kind == tokRParen {
			p.next()
			return callNode{name: t.text}, nil
		}
		for {
			a, err := p.expr()
			if err != nil {
				return nil, err
			}
			args = append(args, a)
			sep := p.next()
			if sep.kind == tokRParen {
				return callNode{name: t.text, args: args}, nil
			}
			if sep.kind != tokComma {
				return nil, &SyntaxError{Pos: sep.pos, Msg: fmt.Sprintf("expected ',' or ')', found %s", sep.kind)}
			}
		}
	case tokLParen:
		n, err := p.expr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(tokRParen); err != nil {
			return nil, err
		}
		return n, nil
	}
	return nil, &SyntaxError{Pos: t.pos, Msg: fmt.Sprintf("unexpected %s", t.kind)}
}

// parse parses a whole expression.
func parse(input string) (node, error) {
	toks, err := lex(input)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	n, err := p.expr()
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != tokEOF {
		return nil, &SyntaxError{Pos: t.pos, Msg: fmt.Sprintf("unexpected %s after the expression", t.kind)}
	}
	return n, nil
}

// Eval parses and evaluates an expression.
func Eval(expr string) (float64, error) { return EvalWith(expr, nil) }

// EvalWith parses and evaluates an expression with variables.
func EvalWith(expr string, vars map[string]float64) (float64, error) {
	n, err := parse(expr)
	if err != nil {
		return 0, err
	}
	return n.eval(vars)
}
