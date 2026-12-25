package asm

import (
	"fmt"
	"strconv"
	"strings"
)

type tokKind int

const (
	tEOF   tokKind = iota
	tIdent         // symbol, mnemonic, directive, "."
	tNum           // integer literal or character
	tLocal         // local label reference: 1b, 2f
	tStr           // "string"
	tAcc           // $0, $1
	tPunct         // operators and punctuation
)

type token struct {
	kind tokKind
	s    string
	n    int64
}

func (t token) String() string {
	switch t.kind {
	case tEOF:
		return "end of line"
	case tStr:
		return strconv.Quote(t.s)
	}
	return "'" + t.s + "'"
}

var puncts = []string{"<<", ">>", "==", "!=", "<=", ">=", "&&", "||",
	",", "[", "]", "(", ")", "+", "-", "*", "/", "%", "~", "^", "&", "|", "<", ">", "!", ":", "="}

func isIdentStart(c byte) bool {
	return c == '_' || c == '.' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isIdentChar(c byte) bool { return isIdentStart(c) || c >= '0' && c <= '9' }

func isAlnum(c byte) bool { return isIdentChar(c) && c != '.' }

// lex splits one source line into tokens; comments (';' or '#') end it.
func lex(line string) ([]token, error) {
	var toks []token
	i := 0
	for i < len(line) {
		c := line[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == ';' || c == '#':
			i = len(line)
		case c == '"':
			j := i + 1
			var sb strings.Builder
			for j < len(line) && line[j] != '"' {
				if line[j] == '\\' && j+1 < len(line) {
					j++
				}
				sb.WriteByte(line[j])
				j++
			}
			if j >= len(line) {
				return nil, fmt.Errorf("unterminated string")
			}
			toks = append(toks, token{kind: tStr, s: sb.String()})
			i = j + 1
		case c == '\'':
			// 'c' or '\c'
			j := i + 1
			if j < len(line) && line[j] == '\\' {
				j++
			}
			if j+1 >= len(line) || line[j+1] != '\'' {
				return nil, fmt.Errorf("bad character literal")
			}
			v := int64(line[j])
			if line[j-1] == '\\' && j-1 > i {
				switch line[j] {
				case 'n':
					v = '\n'
				case 't':
					v = '\t'
				case '0':
					v = 0
				}
			}
			toks = append(toks, token{kind: tNum, s: line[i : j+2], n: v})
			i = j + 2
		case c == '$':
			j := i + 1
			for j < len(line) && isAlnum(line[j]) {
				j++
			}
			s := line[i:j]
			if s != "$0" && s != "$1" {
				return nil, fmt.Errorf("unknown accumulator %q (only $0 and $1)", s)
			}
			toks = append(toks, token{kind: tAcc, s: s, n: int64(s[1] - '0')})
			i = j
		case c >= '0' && c <= '9':
			j := i
			for j < len(line) && isAlnum(line[j]) {
				j++
			}
			s := line[i:j]
			t, err := lexNumber(s)
			if err != nil {
				return nil, err
			}
			toks = append(toks, t)
			i = j
		case isIdentStart(c):
			j := i
			for j < len(line) && isIdentChar(line[j]) {
				j++
			}
			toks = append(toks, token{kind: tIdent, s: line[i:j]})
			i = j
		default:
			found := false
			for _, p := range puncts {
				if strings.HasPrefix(line[i:], p) {
					toks = append(toks, token{kind: tPunct, s: p})
					i += len(p)
					found = true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("unexpected character %q", c)
			}
		}
	}
	return toks, nil
}

func lexNumber(s string) (token, error) {
	clean := strings.ReplaceAll(s, "_", "")
	// Local label references: digits followed by b or f, e.g. 1b, 12f.
	if n := len(clean); n >= 2 && (clean[n-1] == 'b' || clean[n-1] == 'f') {
		if v, err := strconv.ParseInt(clean[:n-1], 10, 64); err == nil {
			// "0b" with nothing after it, or 1b, 2f, ...; but 0b101 is binary.
			return token{kind: tLocal, s: s, n: v}, nil
		}
	}
	base := 10
	digits := clean
	if len(clean) > 2 && clean[0] == '0' {
		switch clean[1] {
		case 'x', 'X':
			base, digits = 16, clean[2:]
		case 'b', 'B':
			base, digits = 2, clean[2:]
		case 'o', 'O':
			base, digits = 8, clean[2:]
		}
	}
	v, err := strconv.ParseUint(digits, base, 64)
	if err != nil || v > 1<<62 {
		return token{}, fmt.Errorf("bad number %q", s)
	}
	return token{kind: tNum, s: s, n: int64(v)}, nil
}
