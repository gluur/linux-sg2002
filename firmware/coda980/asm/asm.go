// Package asm assembles BIT source into the sections of a CODA980 firmware
// image. The instruction set is package isa (fw2); the file format is package
// image (fw1 section 2).
//
// Assembly runs whole passes over the source until every symbol, local label
// and section layout is the same as in the pass before; the diagnostics of the
// last pass are the result.
package asm

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"nanokvm-bitfw/image"
	"nanokvm-bitfw/isa"
)

// Options control an assembly.
type Options struct {
	// Probe allows raw words (.word) in code sections, for our own hardware
	// probes. The result is then marked non-conforming.
	Probe bool
	// IncludeDirs are searched for .include files after the including file's
	// own directory.
	IncludeDirs []string
	// Defines are symbols set before the first line, as by .set.
	Defines map[string]int64
	// ReadFile reads source files; nil means os.ReadFile.
	ReadFile func(string) ([]byte, error)
}

// Pos is a source position.
type Pos struct {
	File string
	Line int
	// Macro and At name the macro expansion the line came from, if any.
	Macro string
	At    *Pos
}

func (p Pos) String() string {
	s := fmt.Sprintf("%s:%d", p.File, p.Line)
	if p.Macro != "" && p.At != nil {
		s += fmt.Sprintf(" (macro %s from %s)", p.Macro, p.At)
	}
	return s
}

// Diag is an error or warning.
type Diag struct {
	Pos  Pos
	Msg  string
	Warn bool
}

func (d Diag) String() string {
	kind := "error"
	if d.Warn {
		kind = "warning"
	}
	return fmt.Sprintf("%s: %s: %s", d.Pos, kind, d.Msg)
}

// Errors is returned when assembly fails. It holds every diagnostic, warnings
// included.
type Errors []Diag

func (e Errors) Error() string {
	var sb strings.Builder
	n := 0
	for _, d := range e {
		if !d.Warn {
			if n > 0 {
				sb.WriteByte('\n')
			}
			sb.WriteString(d.String())
			n++
		}
	}
	return sb.String()
}

// SecKind is the kind of a section.
type SecKind int

const (
	Boot    SecKind = iota // program words 0-2047, downloaded by the host
	Overlay                // code fetched by the firmware with DMA (cmd 0xB)
	Payload                // data fetched by the firmware with DMA (cmd 0x3)
)

func (k SecKind) String() string { return [...]string{"boot", "overlay", "payload"}[k] }

// Section is assembled output placed at a run address and a file offset.
type Section struct {
	Name    string
	Kind    SecKind
	Base    int // run address of Words[0]
	Order   image.Order
	Words   []uint16
	FileOff int // in words, set by layout
	loc     int
}

// Filler is the word that pads gaps: nop in code, 0 in payloads.
func (s *Section) Filler() uint16 {
	if s.Kind == Payload {
		return 0
	}
	return isa.Nop
}

// Symbol is a defined symbol.
type Symbol struct {
	Name  string
	Value Value
	Label bool
	Sec   string // for labels
	Pos   Pos
}

// Line is one listing entry.
type Line struct {
	Sec   *Section
	Addr  int
	Words []uint16
	Pos   Pos
	Text  string
}

// Result is a successful assembly.
type Result struct {
	Sections      []*Section
	Symbols       []Symbol
	Listing       []Line
	Warnings      []Diag
	Probe         bool // assembled with Options.Probe
	NonConforming bool // raw words were placed in code
	Passes        int
}

// Image builds the firmware file (fw1 section 2).
func (r *Result) Image() ([]byte, error) {
	var ch []image.Chunk
	for _, s := range r.Sections {
		ch = append(ch, image.Chunk{Off: s.FileOff, Words: s.Words, Order: s.Order, Fill: s.Filler()})
	}
	return image.Build(ch)
}

// Section returns the section with the given name, or nil.
func (r *Result) Section(name string) *Section {
	for _, s := range r.Sections {
		if s.Name == name {
			return s
		}
	}
	return nil
}

const maxPasses = 20

// Assemble assembles the file at path.
func Assemble(path string, opt Options) (*Result, error) {
	if opt.ReadFile == nil {
		opt.ReadFile = os.ReadFile
	}
	cache := map[string][]string{}
	var prev *pass
	for n := 1; n <= maxPasses; n++ {
		p := newPass(&opt, prev, cache)
		p.run(path)
		if prev != nil && p.sameAs(prev) {
			return p.result(n)
		}
		prev = p
	}
	errs := append(Errors{}, prev.diags...)
	errs = append(errs, Diag{Pos: Pos{File: path}, Msg: fmt.Sprintf("layout did not settle after %d passes", maxPasses)})
	return nil, errs
}

type secAddr struct {
	sec  *Section
	addr int
}

// rec is one emitted item in a section: an instruction, filler or data.
type rec struct {
	addr, words int
	op          *isa.Op  // nil for raw data
	in          isa.Inst // the decoded instruction, when ok
	ok          bool
	pos         Pos
}

type loopRec struct {
	sec       *Section
	addr, end int
	pos       Pos
}

type macro struct {
	name     string
	params   []string
	defaults map[string]string
	body     []srcLine
	pos      Pos
}

type srcLine struct {
	text string
	pos  Pos
}

type frame struct {
	lines []srcLine
	i     int
	macro string
	args  map[string]string
	id    int
	at    *Pos
	file  string // for .include of files: the including file's path
}

type ifState struct {
	active, taken, inElse bool
}

type pass struct {
	opt    *Options
	prev   *pass
	cache  map[string][]string
	syms   map[string]*Symbol
	locals map[int][]int64
	secs   map[string]*Section
	order  []*Section
	cur    *Section
	macros map[string]*macro
	diags  []Diag
	lines  []Line
	hist   map[*Section][]rec
	starts map[*Section]map[int]bool
	loops  []loopRec
	calls  []secAddr
	frames []*frame
	ifs    []ifState
	pos    Pos
	nexp   int
	depth  int
	nonCon bool
}

func newPass(opt *Options, prev *pass, cache map[string][]string) *pass {
	p := &pass{
		opt: opt, prev: prev, cache: cache,
		syms:   map[string]*Symbol{},
		locals: map[int][]int64{},
		secs:   map[string]*Section{},
		macros: map[string]*macro{},
		hist:   map[*Section][]rec{},
		starts: map[*Section]map[int]bool{},
	}
	boot := &Section{Name: "boot", Kind: Boot}
	p.secs["boot"] = boot
	p.order = append(p.order, boot)
	p.cur = boot
	names := make([]string, 0, len(opt.Defines))
	for k := range opt.Defines {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		p.syms[k] = &Symbol{Name: k, Value: Value{N: opt.Defines[k]}, Pos: Pos{File: "<command line>"}}
	}
	return p
}

func (p *pass) errorf(format string, a ...any) {
	p.diags = append(p.diags, Diag{Pos: p.pos, Msg: fmt.Sprintf(format, a...)})
}

func (p *pass) warnf(format string, a ...any) {
	p.diags = append(p.diags, Diag{Pos: p.pos, Msg: fmt.Sprintf(format, a...), Warn: true})
}

func (p *pass) hasErrors() bool {
	for _, d := range p.diags {
		if !d.Warn {
			return true
		}
	}
	return false
}

// sameAs reports whether the pass reached the same symbols, local labels and
// layout as q.
func (p *pass) sameAs(q *pass) bool {
	if len(p.syms) != len(q.syms) || len(p.order) != len(q.order) || len(p.locals) != len(q.locals) {
		return false
	}
	for k, s := range p.syms {
		t, ok := q.syms[k]
		if !ok || t.Value != s.Value {
			return false
		}
	}
	for k, l := range p.locals {
		m := q.locals[k]
		if len(m) != len(l) {
			return false
		}
		for i := range l {
			if l[i] != m[i] {
				return false
			}
		}
	}
	for i, s := range p.order {
		t := q.order[i]
		if s.Name != t.Name || s.FileOff != t.FileOff || len(s.Words) != len(t.Words) || s.Base != t.Base {
			return false
		}
	}
	return true
}

func (p *pass) result(n int) (*Result, error) {
	if p.hasErrors() {
		return nil, Errors(p.diags)
	}
	r := &Result{Sections: p.order, Listing: p.lines, Warnings: p.diags, Probe: p.opt.Probe, NonConforming: p.nonCon, Passes: n}
	for _, s := range p.syms {
		r.Symbols = append(r.Symbols, *s)
	}
	sort.Slice(r.Symbols, func(i, j int) bool { return r.Symbols[i].Name < r.Symbols[j].Name })
	return r, nil
}

// ---- source handling ----

func (p *pass) readSource(path string) ([]string, error) {
	if l, ok := p.cache[path]; ok {
		return l, nil
	}
	b, err := p.opt.ReadFile(path)
	if err != nil {
		return nil, err
	}
	l := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	p.cache[path] = l
	return l, nil
}

func (p *pass) pushFile(path string) error {
	if p.depth >= 32 {
		return fmt.Errorf("includes or macros nested too deeply")
	}
	l, err := p.readSource(path)
	if err != nil {
		return err
	}
	f := &frame{file: path}
	for i, t := range l {
		f.lines = append(f.lines, srcLine{text: t, pos: Pos{File: path, Line: i + 1}})
	}
	p.frames = append(p.frames, f)
	p.depth++
	return nil
}

func (p *pass) run(path string) {
	if err := p.pushFile(path); err != nil {
		p.diags = append(p.diags, Diag{Pos: Pos{File: path}, Msg: err.Error()})
		return
	}
	for len(p.frames) > 0 {
		f := p.frames[len(p.frames)-1]
		if f.i >= len(f.lines) {
			p.frames = p.frames[:len(p.frames)-1]
			p.depth--
			continue
		}
		sl := f.lines[f.i]
		f.i++
		text := sl.text
		p.pos = sl.pos
		if f.macro != "" {
			text = substitute(text, f.args, f.id)
			p.pos.Macro, p.pos.At = f.macro, f.at
		}
		p.line(text, f)
	}
	if len(p.ifs) > 0 {
		p.errorf(".if without .endif")
	}
	p.checkLoops()
	p.checkFlow()
	p.layout()
}

// substitute replaces \name with the macro argument and \@ with the
// expansion's unique number.
func substitute(s string, args map[string]string, id int) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			sb.WriteByte(s[i])
			continue
		}
		if s[i+1] == '@' {
			fmt.Fprintf(&sb, "%d", id)
			i++
			continue
		}
		j := i + 1
		for j < len(s) && isAlnum(s[j]) {
			j++
		}
		if v, ok := args[s[i+1:j]]; ok && j > i+1 {
			sb.WriteString(v)
			i = j - 1
			continue
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func (p *pass) active() bool {
	return len(p.ifs) == 0 || p.ifs[len(p.ifs)-1].active
}

// firstWord returns the first word of a line after any labels, lowercased.
func firstWord(s string) string {
	if i := strings.IndexAny(s, ";#"); i >= 0 {
		s = s[:i]
	}
	for _, w := range strings.Fields(s) {
		if strings.HasSuffix(w, ":") {
			continue
		}
		return strings.ToLower(w)
	}
	return ""
}

// line processes one source line.
func (p *pass) line(text string, f *frame) {
	if !p.active() {
		switch firstWord(text) {
		case ".if", ".ifdef", ".ifndef":
			p.ifs = append(p.ifs, ifState{active: false, taken: true})
		case ".else", ".endif":
			p.directive(firstWord(text), &parser{p: p}, text, f)
		}
		return
	}
	toks, err := lex(text)
	if err != nil {
		p.errorf("%v", err)
		return
	}
	ps := &parser{toks: toks, p: p}
	startAddr, startSec := p.cur.loc, p.cur
	startLen := len(p.cur.Words)
	_ = startLen
	// Labels.
	for {
		t := ps.peek()
		if ps.i+1 < len(toks) && toks[ps.i+1].kind == tPunct && toks[ps.i+1].s == ":" {
			if t.kind == tNum {
				ps.i += 2
				p.locals[int(t.n)] = append(p.locals[int(t.n)], int64(p.cur.loc))
				continue
			}
			if t.kind == tIdent && !strings.HasPrefix(t.s, ".") {
				ps.i += 2
				p.defineLabel(t.s)
				continue
			}
		}
		break
	}
	var words []uint16
	if !ps.atEnd() {
		t := ps.next()
		switch {
		case t.kind != tIdent:
			p.errorf("expected an instruction or directive, found %s", t)
		case strings.HasPrefix(t.s, "."):
			words = p.directive(strings.ToLower(t.s), ps, text, f)
		case p.macros[t.s] != nil:
			p.expand(p.macros[t.s], ps)
		default:
			words = p.instruction(strings.ToLower(t.s), ps)
		}
	}
	addr, sec := startAddr, startSec
	if len(words) > 0 && sec == p.cur && p.cur.loc-len(words) != startAddr {
		addr = p.cur.loc - len(words) // .align/.org moved the start
	}
	p.lines = append(p.lines, Line{Sec: sec, Addr: addr, Words: words, Pos: p.pos, Text: text})
}

func (p *pass) defineLabel(name string) {
	if reserved(name) {
		p.errorf("'%s' is reserved and cannot be a label", name)
		return
	}
	if _, ok := p.syms[name]; ok {
		p.errorf("symbol '%s' is already defined", name)
		return
	}
	p.syms[name] = &Symbol{Name: name, Value: Value{N: int64(p.cur.loc)}, Label: true, Sec: p.cur.Name, Pos: p.pos}
}

func (p *pass) symRef(name string) Value {
	if s, ok := p.syms[name]; ok {
		return s.Value
	}
	if p.prev != nil {
		if s, ok := p.prev.syms[name]; ok {
			return s.Value
		}
	}
	p.errorf("undefined symbol '%s'", name)
	return Value{Unknown: true}
}

func (p *pass) localRef(n int, forward bool) (Value, error) {
	defs := p.locals[n]
	if !forward {
		if len(defs) == 0 {
			return Value{Unknown: true}, fmt.Errorf("no local label %d before this line", n)
		}
		return Value{N: defs[len(defs)-1]}, nil
	}
	if p.prev != nil {
		if pd := p.prev.locals[n]; len(pd) > len(defs) {
			return Value{N: pd[len(defs)]}, nil
		}
		return Value{Unknown: true}, fmt.Errorf("no local label %d after this line", n)
	}
	return Value{Unknown: true}, nil
}

func (p *pass) dot() int { return p.cur.loc }

func (p *pass) sectionFunc(fn, name string) (Value, error) {
	var s *Section
	if p.prev != nil {
		s = p.prev.secs[name]
	}
	if s == nil {
		if p.prev != nil {
			return Value{Unknown: true}, fmt.Errorf("no section '%s'", name)
		}
		return Value{Unknown: true}, nil
	}
	switch fn {
	case "fileoff":
		return Value{N: int64(2 * s.FileOff)}, nil
	case "len":
		// Whole groups: DMA reverses groups of four (fw2 5), and lengths
		// must be even.
		return Value{N: int64(image.Padded(len(s.Words)))}, nil
	}
	return Value{N: int64(s.Base)}, nil
}

// ---- emission ----

func (p *pass) emit(words ...uint16) {
	s := p.cur
	idx := s.loc - s.Base
	switch {
	case idx < len(s.Words):
		p.errorf("address %#x in section %s is already used", s.loc, s.Name)
		return
	case idx > len(s.Words):
		for len(s.Words) < idx {
			s.Words = append(s.Words, s.Filler())
		}
	}
	s.Words = append(s.Words, words...)
	s.loc += len(words)
	if s.loc > 0x10000 {
		p.errorf("section %s runs past address 0xffff", s.Name)
	}
}

// pad emits n filler words.
func (p *pass) pad(n int) []uint16 {
	w := make([]uint16, n)
	for i := range w {
		w[i] = p.cur.Filler()
	}
	p.emit(w...)
	if n > 0 && p.cur.Kind != Payload {
		nop := isa.ByName("nop")[0]
		p.record(rec{addr: p.cur.loc - n, words: n, op: nop, in: isa.Inst{Op: nop}, ok: true, pos: p.pos})
	}
	return w
}

// layout places the sections in the file: boot first at word 0, then the
// others in order of first appearance, each on a whole group.
func (p *pass) layout() {
	boot := p.secs["boot"]
	if len(boot.Words) == 0 {
		p.diags = append(p.diags, Diag{Pos: Pos{File: "<layout>"}, Msg: "the boot section is empty"})
	}
	if len(boot.Words) > image.BootWords {
		p.diags = append(p.diags, Diag{Pos: Pos{File: "<layout>"}, Msg: fmt.Sprintf(
			"the boot section is %d words; the host downloads only %d (fw1 R2.3)", len(boot.Words), image.BootWords)})
	}
	off := 0
	for _, s := range p.order {
		if s.Kind == Overlay {
			n := image.Padded(len(s.Words))
			// One load, or 16-word loads: fw2 5.2 ran 16-word ones at 0x848
			// and 0x27F0.
			if !slices.Contains(isa.PDMALens, n) && n%16 != 0 {
				p.diags = append(p.diags, Diag{Pos: Pos{File: "<layout>"}, Warn: true, Msg: fmt.Sprintf(
					"overlay %s is %d words; fw2 5.2 specifies cmd 0xb loads of 4, 8, 16 and 32 words only: make it one such load or a multiple of 16 words, and load it in such pieces", s.Name, n)})
			}
			if s.Base%4 != 0 {
				p.diags = append(p.diags, Diag{Pos: Pos{File: "<layout>"}, Msg: fmt.Sprintf(
					"overlay %s runs at %#x; fw2 5.2 specifies cmd 0xb loads only to word addresses that are multiples of 4", s.Name, s.Base)})
			}
			if s.Base+len(s.Words) > isa.ProgLimit {
				p.diags = append(p.diags, Diag{Pos: Pos{File: "<layout>"}, Msg: fmt.Sprintf(
					"overlay %s reaches word %#x; fw2 specifies program memory only up to word 0x27ff (sections 1, 8)", s.Name, s.Base+len(s.Words)-1)})
			}
		}
		if h := p.hist[s]; len(h) > 0 {
			l := h[len(h)-1]
			if l.op != nil && l.op.Name == "rep" {
				p.diags = append(p.diags, Diag{Pos: l.pos, Msg: "rep: nothing follows it to repeat"})
			}
			if pdmaStart(l) == 1 {
				p.diags = append(p.diags, Diag{Pos: l.pos, Msg: "a cmd 0xb start must be followed by ue1e1 (fw2 5.2, 9.3), but the section ends here"})
			}
		}
		s.FileOff = off
		off += image.Padded(len(s.Words))
	}
	if off*2 > image.MaxBytes {
		p.diags = append(p.diags, Diag{Pos: Pos{File: "<layout>"}, Msg: fmt.Sprintf(
			"the image is %d bytes, more than the %d-byte code buffer (fw1 R2.2)", off*2, image.MaxBytes)})
	}
}

// ---- macros ----

func (p *pass) defineMacro(ps *parser, f *frame) {
	start := p.pos
	t := ps.next()
	if t.kind != tIdent || strings.HasPrefix(t.s, ".") {
		p.errorf(".macro needs a name")
	}
	m := &macro{name: t.s, defaults: map[string]string{}, pos: start}
	for !ps.atEnd() {
		a := ps.next()
		if a.kind != tIdent {
			p.errorf("bad macro parameter %s", a)
			break
		}
		m.params = append(m.params, a.s)
		if ps.accept("=") {
			// Default: the rest of the tokens up to the next comma.
			var parts []string
			for !ps.atEnd() && !ps.isPunct(",") {
				parts = append(parts, ps.next().s)
			}
			m.defaults[a.s] = strings.Join(parts, "")
		}
		if !ps.atEnd() && !ps.accept(",") {
			p.errorf("expected ',' between macro parameters")
			break
		}
	}
	depth := 0
	for f.i < len(f.lines) {
		sl := f.lines[f.i]
		f.i++
		switch firstWord(sl.text) {
		case ".macro":
			depth++
		case ".endm":
			if depth == 0 {
				if _, dup := p.macros[m.name]; dup {
					p.errorf("macro '%s' is already defined", m.name)
				}
				if isa.ByName(strings.ToLower(m.name)) != nil {
					p.errorf("macro '%s' has the name of an instruction", m.name)
				}
				p.macros[m.name] = m
				return
			}
			depth--
		}
		m.body = append(m.body, sl)
	}
	p.errorf(".macro %s without .endm", m.name)
}

// splitArgs splits the rest of a line into comma-separated arguments, keeping
// brackets and parentheses together.
func splitArgs(toks []token) [][]token {
	var out [][]token
	var cur []token
	depth := 0
	for _, t := range toks {
		if t.kind == tPunct {
			switch t.s {
			case "(", "[":
				depth++
			case ")", "]":
				depth--
			case ",":
				if depth == 0 {
					out = append(out, cur)
					cur = nil
					continue
				}
			}
		}
		cur = append(cur, t)
	}
	if len(cur) > 0 || len(out) > 0 {
		out = append(out, cur)
	}
	return out
}

func joinToks(toks []token) string {
	var sb strings.Builder
	for i, t := range toks {
		if i > 0 && t.kind != tPunct && toks[i-1].kind != tPunct {
			sb.WriteByte(' ')
		}
		if t.kind == tStr {
			sb.WriteString(fmt.Sprintf("%q", t.s))
		} else {
			sb.WriteString(t.s)
		}
	}
	return sb.String()
}

func (p *pass) expand(m *macro, ps *parser) {
	if p.depth >= 32 {
		p.errorf("macros nested too deeply")
		return
	}
	args := splitArgs(ps.toks[ps.i:])
	if len(args) > len(m.params) {
		p.errorf("macro %s takes %d arguments, got %d", m.name, len(m.params), len(args))
		return
	}
	vals := map[string]string{}
	for i, name := range m.params {
		if i < len(args) && len(args[i]) > 0 {
			vals[name] = joinToks(args[i])
		} else if d, ok := m.defaults[name]; ok {
			vals[name] = d
		} else {
			p.errorf("macro %s: missing argument '%s'", m.name, name)
			return
		}
	}
	p.nexp++
	at := p.pos
	p.frames = append(p.frames, &frame{lines: m.body, macro: m.name, args: vals, id: p.nexp, at: &at})
	p.depth++
}

// ---- directives ----

func (p *pass) directive(name string, ps *parser, text string, f *frame) []uint16 {
	switch name {
	case ".if", ".ifdef", ".ifndef":
		var cond bool
		if name == ".if" {
			v, err := ps.intExpr()
			if err != nil {
				p.errorf("%v", err)
			} else if v.Unknown {
				p.errorf(".if needs a value known at this point")
			}
			cond = v.N != 0
		} else {
			t := ps.next()
			if t.kind != tIdent {
				p.errorf("%s needs a symbol name", name)
			}
			_, def := p.syms[t.s]
			if !def {
				_, def = p.macros[t.s]
			}
			cond = def == (name == ".ifdef")
		}
		p.ifs = append(p.ifs, ifState{active: cond, taken: cond})
		return nil
	case ".else":
		if len(p.ifs) == 0 {
			p.errorf(".else without .if")
			return nil
		}
		top := &p.ifs[len(p.ifs)-1]
		if top.inElse {
			p.errorf("second .else")
		}
		parentActive := len(p.ifs) < 2 || p.ifs[len(p.ifs)-2].active
		top.inElse = true
		top.active = parentActive && !top.taken
		top.taken = true
		return nil
	case ".endif":
		if len(p.ifs) == 0 {
			p.errorf(".endif without .if")
			return nil
		}
		p.ifs = p.ifs[:len(p.ifs)-1]
		return nil
	case ".macro":
		p.defineMacro(ps, f)
		return nil
	case ".endm":
		p.errorf(".endm without .macro")
		return nil
	case ".include":
		t := ps.next()
		if t.kind != tStr {
			p.errorf(".include needs a quoted file name")
			return nil
		}
		path := p.findInclude(t.s)
		if err := p.pushFile(path); err != nil {
			p.errorf(".include: %v", err)
		}
		return nil
	case ".error", ".warning":
		msg := joinToks(ps.toks[ps.i:])
		if t := ps.peek(); t.kind == tStr && len(ps.toks) == ps.i+1 {
			msg = t.s
		}
		if name == ".error" {
			p.errorf("%s", msg)
		} else {
			p.warnf("%s", msg)
		}
		return nil
	case ".equ", ".set":
		t := ps.next()
		if t.kind != tIdent || strings.HasPrefix(t.s, ".") || reserved(t.s) {
			p.errorf("%s needs a symbol name", name)
			return nil
		}
		if err := ps.expect(","); err != nil {
			p.errorf("%v", err)
			return nil
		}
		v, err := ps.expr()
		if err != nil {
			p.errorf("%v", err)
			return nil
		}
		p.endOfStatement(ps)
		if s, ok := p.syms[t.s]; ok && !(name == ".set" && s.setOnly()) {
			p.errorf("symbol '%s' is already defined", t.s)
			return nil
		}
		p.syms[t.s] = &Symbol{Name: t.s, Value: v, Pos: p.pos}
		if name == ".set" {
			p.syms[t.s].Sec = setMarker
		}
		return nil
	case ".org":
		v, ok := p.knownInt(ps, ".org")
		if !ok {
			return nil
		}
		p.endOfStatement(ps)
		s := p.cur
		if v < int64(s.Base+len(s.Words)) {
			p.errorf(".org %#x goes back over section %s, which already reaches %#x", v, s.Name, s.Base+len(s.Words))
			return nil
		}
		if v > 0xFFFF {
			p.errorf(".org %#x is beyond 0xffff", v)
			return nil
		}
		s.loc = int(v)
		return nil
	case ".align":
		v, ok := p.knownInt(ps, ".align")
		if !ok {
			return nil
		}
		p.endOfStatement(ps)
		if v < 1 || v > 0x10000 {
			p.errorf(".align %d out of range", v)
			return nil
		}
		n := (int(v) - p.cur.loc%int(v)) % int(v)
		return p.pad(n)
	case ".space":
		v, ok := p.knownInt(ps, ".space")
		if !ok {
			return nil
		}
		p.endOfStatement(ps)
		if v < 0 || v > 0x10000 {
			p.errorf(".space %d out of range", v)
			return nil
		}
		return p.pad(int(v))
	case ".word":
		return p.words(ps)
	case ".vectors":
		return p.vectors(ps)
	case ".boot":
		p.endOfStatement(ps)
		p.cur = p.secs["boot"]
		return nil
	case ".overlay", ".payload":
		p.section(name, ps)
		return nil
	}
	p.errorf("unknown directive %s", name)
	return nil
}

// setMarker in Symbol.Sec marks a symbol defined by .set, which .set may
// redefine.
const setMarker = "\x00set"

func (s *Symbol) setOnly() bool { return s.Sec == setMarker }

func (p *pass) endOfStatement(ps *parser) {
	if !ps.atEnd() {
		p.errorf("unexpected %s", ps.peek())
	}
}

func (p *pass) knownInt(ps *parser, what string) (int64, bool) {
	v, err := ps.intExpr()
	if err != nil {
		p.errorf("%s: %v", what, err)
		return 0, false
	}
	if v.Unknown {
		p.errorf("%s needs a value known at this point", what)
		return 0, false
	}
	return v.N, true
}

func (p *pass) findInclude(name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	var from string
	for i := len(p.frames) - 1; i >= 0; i-- {
		if p.frames[i].file != "" {
			from = p.frames[i].file
			break
		}
	}
	dirs := append([]string{filepath.Dir(from)}, p.opt.IncludeDirs...)
	for _, d := range dirs {
		c := filepath.Join(d, name)
		if _, ok := p.cache[c]; ok {
			return c
		}
		if _, err := p.opt.ReadFile(c); err == nil {
			return c
		}
	}
	return filepath.Join(filepath.Dir(from), name)
}

func (p *pass) words(ps *parser) []uint16 {
	code := p.cur.Kind != Payload
	if code {
		if !p.opt.Probe {
			p.errorf(".word in a code section needs -probe: words fw2 does not specify must not appear in a conforming program (fw2 section 8)")
			return nil
		}
		p.warnf(".word in code: this image is NON-CONFORMING (probe build)")
		p.nonCon = true
	}
	var out []uint16
	for _, a := range splitArgs(ps.toks[ps.i:]) {
		sub := &parser{toks: a, p: p}
		v, err := sub.intExpr()
		if err != nil {
			p.errorf(".word: %v", err)
			return nil
		}
		p.endOfStatement(sub)
		if v.N < -0x8000 || v.N > 0xFFFF {
			p.errorf(".word: %d does not fit 16 bits", v.N)
			v.N = 0
		}
		out = append(out, uint16(v.N))
	}
	if len(out) == 0 {
		p.errorf(".word needs at least one value")
		return nil
	}
	p.emit(out...)
	if code {
		p.record(rec{addr: p.cur.loc - len(out), words: len(out), pos: p.pos})
	}
	return out
}

func (p *pass) vectors(ps *parser) []uint16 {
	if p.cur.Kind != Boot || p.cur.loc != 0 {
		p.errorf(".vectors must be at address 0 of the boot section (fw2 section 6)")
		return nil
	}
	v, err := ps.intExpr()
	if err != nil {
		p.errorf(".vectors: %v", err)
		return nil
	}
	p.endOfStatement(ps)
	in := isa.Inst{Op: isa.ByName("jump")[0], CC: isa.CondAlways, Imm: int(v.N)}
	if v.Unknown {
		in.Imm = 0
	}
	w, err := isa.Encode(in)
	if err != nil {
		p.errorf(".vectors: %v", err)
		w = []uint16{isa.Nop, 0}
	}
	for range 15 {
		w = append(w, isa.VectorFiller, isa.Nop)
	}
	p.emit(w...)
	p.record(rec{addr: p.cur.loc - len(w), words: len(w), pos: p.pos})
	return w
}

func (p *pass) section(name string, ps *parser) {
	t := ps.next()
	if t.kind != tIdent || strings.HasPrefix(t.s, ".") || t.s == "boot" {
		p.errorf("%s needs a section name other than boot", name)
		return
	}
	kind := Overlay
	if name == ".payload" {
		kind = Payload
	}
	base := 0
	order := image.Grouped
	var args [][]token
	if ps.accept(",") {
		args = splitArgs(ps.toks[ps.i:])
	}
	if n := len(args); n > 0 && len(args[n-1]) == 1 && args[n-1][0].kind == tIdent &&
		(args[n-1][0].s == "linear" || args[n-1][0].s == "grouped") {
		if args[n-1][0].s == "linear" {
			p.errorf("%s: linear order is gone; DMA from the code buffer reverses groups like the boot download, so the whole file uses one order (fw2 sections 5 and 7)", name)
		}
		args = args[:n-1]
	}
	switch {
	case kind == Overlay && len(args) != 1:
		p.errorf(".overlay NAME, RUN_ADDRESS")
		return
	case kind == Payload && len(args) > 1:
		p.errorf(".payload NAME[, BASE]")
		return
	}
	if len(args) == 1 {
		sub := &parser{toks: args[0], p: p}
		v, ok := p.knownInt(sub, name)
		if !ok {
			return
		}
		p.endOfStatement(sub)
		if v < 0 || v > 0xFFFF {
			p.errorf("%s: address %#x out of range", name, v)
			return
		}
		base = int(v)
	}
	if s, ok := p.secs[t.s]; ok {
		if s.Kind != kind || s.Base != base || s.Order != order {
			p.errorf("section %s was opened with different settings", t.s)
			return
		}
		p.cur = s
		return
	}
	s := &Section{Name: t.s, Kind: kind, Base: base, Order: order, loc: base}
	p.secs[t.s] = s
	p.order = append(p.order, s)
	p.cur = s
}
