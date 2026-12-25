package asm

import (
	"fmt"
	"strings"
)

// Kind is the type of a value: a plain integer or a register-like operand
// that a symbol may stand for (".equ INT_HOST, sr:0x100").
type Kind int

const (
	KInt Kind = iota
	KAcc
	KAR
	KSR
	KIO
)

func (k Kind) String() string {
	return [...]string{"integer", "accumulator", "address register", "special register", "I/O address"}[k]
}

// Value is the result of evaluating an expression. Unknown marks a value that
// depends on a symbol not (yet) defined; it is 0 for layout purposes.
type Value struct {
	K       Kind
	N       int64
	Unknown bool
}

func (v Value) String() string {
	switch v.K {
	case KAcc:
		return fmt.Sprintf("$%d", v.N)
	case KAR:
		return fmt.Sprintf("ar%d", v.N)
	case KSR:
		return fmt.Sprintf("sr:%#x", v.N)
	case KIO:
		return fmt.Sprintf("io:%#x", v.N)
	}
	return fmt.Sprintf("%#x", v.N)
}

// parser walks the tokens of one statement.
type parser struct {
	toks []token
	i    int
	p    *pass
}

func (ps *parser) peek() token {
	if ps.i < len(ps.toks) {
		return ps.toks[ps.i]
	}
	return token{kind: tEOF}
}

func (ps *parser) next() token {
	t := ps.peek()
	if ps.i < len(ps.toks) {
		ps.i++
	}
	return t
}

func (ps *parser) isPunct(s string) bool {
	t := ps.peek()
	return t.kind == tPunct && t.s == s
}

func (ps *parser) accept(s string) bool {
	if ps.isPunct(s) {
		ps.i++
		return true
	}
	return false
}

func (ps *parser) expect(s string) error {
	if !ps.accept(s) {
		return fmt.Errorf("expected '%s', found %s", s, ps.peek())
	}
	return nil
}

func (ps *parser) atEnd() bool { return ps.i >= len(ps.toks) }

// Binary operators by precedence, lowest first.
var binops = [][]string{
	{"||"},
	{"&&"},
	{"|"},
	{"^"},
	{"&"},
	{"==", "!="},
	{"<", "<=", ">", ">="},
	{"<<", ">>"},
	{"+", "-"},
	{"*", "/", "%"},
}

func (ps *parser) expr() (Value, error) { return ps.binary(0) }

// intExpr evaluates an expression that must be an integer.
func (ps *parser) intExpr() (Value, error) {
	v, err := ps.expr()
	if err != nil {
		return v, err
	}
	if v.K != KInt {
		return v, fmt.Errorf("expected an integer, found %s %s", v.K, v)
	}
	return v, nil
}

func (ps *parser) binary(level int) (Value, error) {
	if level == len(binops) {
		return ps.unary()
	}
	l, err := ps.binary(level + 1)
	if err != nil {
		return l, err
	}
	for {
		t := ps.peek()
		op := ""
		if t.kind == tPunct {
			for _, o := range binops[level] {
				if t.s == o {
					op = o
				}
			}
		}
		if op == "" {
			return l, nil
		}
		ps.next()
		r, err := ps.binary(level + 1)
		if err != nil {
			return r, err
		}
		if l.K != KInt || r.K != KInt {
			return l, fmt.Errorf("'%s' needs integers, not %s and %s", op, l.K, r.K)
		}
		v := Value{Unknown: l.Unknown || r.Unknown}
		a, b := l.N, r.N
		bool2 := func(c bool) int64 {
			if c {
				return 1
			}
			return 0
		}
		switch op {
		case "||":
			v.N = bool2(a != 0 || b != 0)
		case "&&":
			v.N = bool2(a != 0 && b != 0)
		case "|":
			v.N = a | b
		case "^":
			v.N = a ^ b
		case "&":
			v.N = a & b
		case "==":
			v.N = bool2(a == b)
		case "!=":
			v.N = bool2(a != b)
		case "<":
			v.N = bool2(a < b)
		case "<=":
			v.N = bool2(a <= b)
		case ">":
			v.N = bool2(a > b)
		case ">=":
			v.N = bool2(a >= b)
		case "<<", ">>":
			if b < 0 || b > 62 {
				if !v.Unknown {
					return v, fmt.Errorf("shift count %d out of range", b)
				}
				b = 0
			}
			if op == "<<" {
				v.N = a << b
			} else {
				v.N = a >> b
			}
		case "+":
			v.N = a + b
		case "-":
			v.N = a - b
		case "*":
			v.N = a * b
		case "/", "%":
			if b == 0 {
				if !v.Unknown {
					return v, fmt.Errorf("division by zero")
				}
				break
			}
			if op == "/" {
				v.N = a / b
			} else {
				v.N = a % b
			}
		}
		l = v
	}
}

func (ps *parser) unary() (Value, error) {
	for _, op := range []string{"-", "~", "!", "+"} {
		if ps.accept(op) {
			v, err := ps.unary()
			if err != nil {
				return v, err
			}
			if v.K != KInt {
				return v, fmt.Errorf("'%s' needs an integer, not %s", op, v.K)
			}
			switch op {
			case "-":
				v.N = -v.N
			case "~":
				v.N = ^v.N
			case "!":
				if v.N == 0 {
					v.N = 1
				} else {
					v.N = 0
				}
			}
			return v, nil
		}
	}
	return ps.primary()
}

func (ps *parser) primary() (Value, error) {
	t := ps.next()
	switch t.kind {
	case tNum:
		return Value{N: t.n}, nil
	case tLocal:
		return ps.p.localRef(int(t.n), t.s[len(t.s)-1] == 'f')
	case tAcc:
		return Value{K: KAcc, N: t.n}, nil
	case tPunct:
		if t.s == "(" {
			v, err := ps.expr()
			if err != nil {
				return v, err
			}
			return v, ps.expect(")")
		}
	case tIdent:
		name := t.s
		if name == "." {
			return Value{N: int64(ps.p.dot())}, nil
		}
		if r, ok := arReg(name); ok {
			return Value{K: KAR, N: int64(r)}, nil
		}
		if (name == "sr" || name == "io") && ps.isPunct(":") {
			ps.next()
			v, err := ps.unary()
			if err != nil {
				return v, err
			}
			if v.K != KInt {
				return v, fmt.Errorf("%s: needs an integer, not %s", name, v.K)
			}
			v.K = KSR
			if name == "io" {
				v.K = KIO
			}
			return v, nil
		}
		if ps.isPunct("(") {
			switch name {
			case "fileoff", "len", "runaddr":
				ps.next()
				a := ps.next()
				if a.kind != tIdent {
					return Value{}, fmt.Errorf("%s() needs a section name", name)
				}
				if err := ps.expect(")"); err != nil {
					return Value{}, err
				}
				return ps.p.sectionFunc(name, a.s)
			case "defined":
				ps.next()
				a := ps.next()
				if a.kind != tIdent {
					return Value{}, fmt.Errorf("defined() needs a symbol name")
				}
				if err := ps.expect(")"); err != nil {
					return Value{}, err
				}
				_, ok := ps.p.syms[a.s]
				if ok {
					return Value{N: 1}, nil
				}
				return Value{N: 0}, nil
			}
		}
		if reserved(name) {
			return Value{}, fmt.Errorf("'%s' is reserved", name)
		}
		return ps.p.symRef(name), nil
	}
	return Value{}, fmt.Errorf("expected an expression, found %s", t)
}

func arReg(s string) (int, bool) {
	if len(s) == 3 && strings.HasPrefix(s, "ar") && s[2] >= '0' && s[2] <= '7' {
		return int(s[2] - '0'), true
	}
	return 0, false
}

func reserved(s string) bool {
	if _, ok := arReg(s); ok {
		return true
	}
	switch s {
	case "sr", "io", ".":
		return true
	}
	return false
}
