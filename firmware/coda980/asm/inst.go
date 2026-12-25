package asm

import (
	"fmt"
	"slices"
	"strings"

	"nanokvm-bitfw/isa"
)

// operand is a parsed instruction operand: a value, or a data-memory
// reference in brackets.
type operand struct {
	mem  bool
	ind  bool  // [arN]
	val  Value // the value, the direct address, or the address register
	inc  Value // post-increment for [arN]+k
	text string
}

func (ps *parser) operand() (operand, error) {
	start := ps.i
	if ps.accept("[") {
		v, err := ps.expr()
		if err != nil {
			return operand{}, err
		}
		if err := ps.expect("]"); err != nil {
			return operand{}, err
		}
		o := operand{mem: true, val: v}
		switch v.K {
		case KAR:
			o.ind = true
			if ps.accept("+") {
				inc, err := ps.intExpr()
				if err != nil {
					return operand{}, err
				}
				o.inc = inc
			}
		case KInt:
			if ps.isPunct("+") {
				return operand{}, fmt.Errorf("a post-increment needs an address register: [arN]+k")
			}
		default:
			return operand{}, fmt.Errorf("a data operand is [address] or [arN], not [%s]", v.K)
		}
		o.text = joinToks(ps.toks[start:ps.i])
		return o, nil
	}
	v, err := ps.expr()
	if err != nil {
		return operand{}, err
	}
	return operand{val: v, text: joinToks(ps.toks[start:ps.i])}, nil
}

func (ps *parser) operands() ([]operand, error) {
	var ops []operand
	if ps.atEnd() {
		return nil, nil
	}
	for {
		o, err := ps.operand()
		if err != nil {
			return nil, err
		}
		ops = append(ops, o)
		if ps.atEnd() {
			return ops, nil
		}
		if err := ps.expect(","); err != nil {
			return nil, err
		}
	}
}

// resolveOp finds the operation for a mnemonic, splitting off a condition
// suffix where the operation takes one.
func resolveOp(name string, ops []operand) (*isa.Op, int, error) {
	cands := isa.ByName(name)
	cc := isa.CondAlways
	if cands == nil {
		if i := strings.LastIndexByte(name, '.'); i > 0 {
			if c, ok := isa.CondByName(name[i+1:]); ok {
				for _, o := range isa.ByName(name[:i]) {
					if o.HasCond() {
						cands, cc = []*isa.Op{o}, c
					}
				}
			} else if name[i+1:] == "6" || isa.ByName(name[:i]) != nil && isa.ByName(name[:i])[0].HasCond() {
				return nil, 0, fmt.Errorf("unknown condition '%s' (gt ge lt le nz z; cc 6 is unspecified)", name[i+1:])
			}
		}
	}
	switch len(cands) {
	case 0:
		return nil, 0, fmt.Errorf("unknown instruction '%s' (fw2 section 3 lists the specified ones)", name)
	case 1:
		return cands[0], cc, nil
	}
	// lsl and lsr: the operand form decides (fw2 3.1 or 3.4).
	mem := len(ops) == 2 && ops[1].mem
	for _, o := range cands {
		if (o.Form == isa.FMem) == mem {
			return o, cc, nil
		}
	}
	return cands[0], cc, nil
}

// instruction assembles one instruction and emits it.
func (p *pass) instruction(name string, ps *parser) []uint16 {
	if p.cur.Kind == Payload {
		p.errorf("instructions are not allowed in payload section %s", p.cur.Name)
		return nil
	}
	ops, err := ps.operands()
	if err != nil {
		p.errorf("%s: %v", name, err)
		return nil
	}
	op, cc, err := resolveOp(name, ops)
	if err != nil {
		p.errorf("%v", err)
		return nil
	}
	addr := p.cur.loc
	in, unknown, err := p.build(op, cc, ops, addr)
	var words []uint16
	if err == nil && !unknown {
		if err = isa.Conform(in); err == nil {
			words, err = isa.Encode(in)
		}
	}
	if err != nil {
		p.errorf("%v", err)
	}
	if words == nil {
		words = make([]uint16, op.Words) // placeholder keeps the layout
		words[0] = op.Match
	}
	p.emit(words...)
	r := rec{addr: addr, words: len(words), op: op, pos: p.pos}
	if err == nil && !unknown {
		r.in, r.ok = in, true
		switch op.Name {
		case "loop":
			p.loops = append(p.loops, loopRec{sec: p.cur, addr: addr, end: in.Imm, pos: p.pos})
		case "call", "rcall":
			p.calls = append(p.calls, secAddr{p.cur, addr})
		case "reti":
			p.warnf("reti: fw2 9.6 forbids a bare reti; it may only end an interrupt handler, and fw2 specifies no interrupt source (6.1)")
		}
		if op.Name == "mtsri" && in.N == isa.SRDMACmd && in.Imm == isa.DMAToProgram {
			p.checkPDMA(addr)
		}
		if _, ok := isa.SRValues[in.N]; ok && op.Name == "mtsr" {
			p.checkSRValue(addr, in.N, in.A)
		}
	}
	p.record(r)
	return words
}

// pdmaStart reports whether r starts a cmd 0xb transfer: 1 for mtsri
// sr:0x113, 0xb; 2 for mtsr sr:0x113, whose command is not known statically;
// 0 otherwise.
func pdmaStart(r rec) int {
	switch {
	case !r.ok || r.in.N != isa.SRDMACmd:
		return 0
	case r.op.Name == "mtsri" && r.in.Imm == isa.DMAToProgram:
		return 1
	case r.op.Name == "mtsr":
		return 2
	}
	return 0
}

// checkPDMA checks the length and internal address of a cmd 0xb start
// against fw2 5.2, where the straight-line code just before the start sets
// them with mtsri.
func (p *pass) checkPDMA(addr int) {
	h := p.hist[p.cur]
	at := addr
	seenLen, seenInt := false, false
	for i := len(h) - 1; i >= 0 && !(seenLen && seenInt); i-- {
		r := h[i]
		if r.addr+r.words != at || !r.ok {
			return
		}
		at = r.addr
		switch {
		case r.op.Form == isa.FSrImm && r.in.N == isa.SRDMALen && !seenLen:
			seenLen = true
			if !slices.Contains(isa.PDMALens, r.in.Imm) {
				p.errorf("cmd 0xb with length %d words; fw2 5.2 specifies only 4, 8, 16 and 32", r.in.Imm)
			}
		case r.op.Form == isa.FSrImm && r.in.N == isa.SRDMAInt && !seenInt:
			seenInt = true
			if r.in.Imm%4 != 0 {
				p.errorf("cmd 0xb to program word %#x; fw2 5.2 specifies only word addresses that are multiples of 4", r.in.Imm)
			} else if r.in.Imm >= isa.ProgLimit {
				p.errorf("cmd 0xb to program word %#x; fw2 specifies program memory only up to word 0x27ff (sections 1, 8)", r.in.Imm)
			}
		case r.op.Form == isa.FSrAcc && r.in.N == isa.SRDMALen:
			seenLen = true
		case r.op.Form == isa.FSrAcc && r.in.N == isa.SRDMAInt:
			seenInt = true
		case r.op.HasCond() || r.op.Form == isa.FJr || r.op.Name == "reti":
			return // control flow: stop at the straight-line block
		}
	}
}

// checkSRValue checks the value an mtsr writes to a register with a single
// specified value (isa.SRValues: sr:0x100 in fw2 v5 section 5, the constant
// rows of fw3a section 2 and its flush command). It follows the straight-line
// code before the mtsr and evaluates the instructions that build constants;
// a known wrong value is an error, and an unknown one a warning.
func (p *pass) checkSRValue(addr, n, acc int) {
	want := isa.SRValues[n]
	src := "fw3a"
	h := p.hist[p.cur]
	at := addr
	first := len(h)
	for i := len(h) - 1; i >= 0; i-- {
		r := h[i]
		if r.addr+r.words != at || !r.ok || r.op.HasCond() || r.op.Form == isa.FJr || r.op.Name == "reti" {
			break
		}
		at = r.addr
		first = i
	}
	var val [2]int64
	var known [2]bool
	for _, r := range h[first:] {
		w := r.in.WritesAcc()
		if w < 0 {
			continue
		}
		v, ok := constStep(r.in, val, known)
		val[w], known[w] = v, ok
	}
	if n == isa.SRStreamLimit {
		// fw3b R5.1 lets a slice set the length field: L << 8 | 3.
		if v := val[acc]; known[acc] && !isa.StreamLimitOK(v) {
			p.errorf("mtsr sr:0x12d, $%d writes %#x; fw3a specifies 0x20003 and fw3b R5.1 L << 8 | 3 with L a multiple of 512", acc, v)
		}
		return
	}
	switch {
	case !known[acc] && n == isa.SRHostInt:
		p.warnf("mtsr sr:0x100, $%d: bitas cannot see the value; fw2 section 5 specifies only 1 (set it with mv.b $%d, 1 just before)", acc, acc)
	case !known[acc]:
		p.warnf("mtsr sr:%#x, $%d: bitas cannot see the value; %s specifies only %#x (build it in straight-line code just before)", n, acc, src, want)
	case known[acc] && val[acc] >= 0 && val[acc] <= 0xFFFF_FFFF && isa.SRValueOK(n, uint32(val[acc])):
	case val[acc] != int64(want) && n == isa.SRHostInt:
		p.errorf("mtsr sr:0x100, $%d writes %d; fw2 section 5 specifies only the value 1 (2 does not raise the interrupt)", acc, val[acc])
	case val[acc] != int64(want):
		p.errorf("mtsr sr:%#x, $%d writes %#x; %s specifies only %#x", n, acc, val[acc], src, want)
	}
}

// constStep evaluates one instruction that writes an accumulator, for the
// instructions that build constants; ok is false for any other.
func constStep(in isa.Inst, val [2]int64, known [2]bool) (int64, bool) {
	a := in.A
	cur, curOK := val[a], known[a]
	switch in.Op.Name {
	case "mv.b", "mv.h":
		return int64(in.Imm), true
	case "mv.w":
		return val[in.Src], known[in.Src]
	case "lsl":
		if in.Op.Form == isa.FImm7 && curOK {
			return cur << in.Imm & (1<<36 - 1), true
		}
	case "lsr":
		if in.Op.Form == isa.FImm7 && curOK && cur >= 0 {
			return cur >> in.Imm, true
		}
	case "or.h":
		return cur | int64(in.Imm), curOK
	case "and.h":
		return cur & int64(in.Imm), curOK
	case "add.h", "add.b":
		return cur + int64(in.Imm), curOK
	case "sub.h", "sub.b":
		return cur - int64(in.Imm), curOK
	}
	return 0, false
}

// record notes an emitted item and checks the rules that tie it to the item
// just before it: the instruction after rep must be one word long (fw2 3.9),
// the instruction after a cmd 0xb start must be ue1e1 (fw2 5.2, 9.3), and
// ue1e1 may come only there (fw2 9.5).
func (p *pass) record(r rec) {
	h := p.hist[p.cur]
	var l *rec
	if n := len(h); n > 0 && h[n-1].addr+h[n-1].words == r.addr {
		l = &h[n-1]
	}
	if l != nil && l.op != nil && l.op.Name == "rep" {
		single := r.words == 1 || r.op != nil && r.op.Name == "nop"
		if r.op == nil || !single {
			p.errorf("the instruction after rep must be one word long (fw2 3.9)")
		}
	}
	isWait := r.op != nil && r.op.Name == "ue1e1"
	start := 0
	if l != nil {
		start = pdmaStart(*l)
	}
	switch {
	case start == 1 && !isWait:
		p.errorf("the instruction after a cmd 0xb start (mtsri sr:0x113, 0xb) must be ue1e1 (fw2 5.2, 9.3)")
	case start == 2 && !isWait:
		p.warnf("if this mtsr writes command 0xb to sr:0x113, the next instruction must be ue1e1 (fw2 5.2, 9.3); bitas cannot see the value")
	case start == 0 && isWait:
		p.errorf("ue1e1 hangs the BIT unless it directly follows the write of cmd 0xb to sr:0x113 (fw2 5.2, 9.5)")
	case start == 2 && isWait:
		// mtsr sr:0x113 then ue1e1: the value must be 0xb, which bitas cannot see.
	}
	if p.starts[p.cur] == nil {
		p.starts[p.cur] = map[int]bool{}
	}
	if r.op != nil && r.op.Name == "nop" {
		for a := r.addr; a < r.addr+r.words; a++ {
			p.starts[p.cur][a] = true
		}
	} else if r.op != nil {
		p.starts[p.cur][r.addr] = true
	}
	p.hist[p.cur] = append(h, r)
}

// checkLoops enforces the loop rules of fw2 3.9 and 9.9: a body of at least
// two instructions ending at END, a one-word instruction at END, and no loop
// inside another loop's body. Loops reached through a call from a body are
// checked by checkFlow.
func (p *pass) checkLoops() {
	for _, l := range p.loops {
		start := l.addr + 2
		pos := p.pos
		p.pos = l.pos
		n := 0
		for a := start; a <= l.end; a++ {
			if p.starts[l.sec][a] {
				n++
			}
		}
		switch {
		case l.end < start:
			p.errorf("loop: END %#x is before the body, which starts at %#x", l.end, start)
		case !p.starts[l.sec][l.end]:
			p.errorf("loop: END %#x is not the start of an instruction in section %s", l.end, l.sec.Name)
		case n < 2:
			p.errorf("loop: the body has %d instruction(s); fw2 3.9 requires at least two", n)
		default:
			for _, r := range p.hist[l.sec] {
				if r.addr == l.end && r.op != nil && r.op.Words != 1 {
					p.errorf("loop: the instruction at END %#x is %s, two words long; fw2 3.9 requires a one-word instruction there", l.end, r.op.Name)
				}
			}
		}
		for _, m := range p.loops {
			if m.sec == l.sec && m.addr >= start && m.addr <= l.end {
				p.errorf("loop at %#x is inside the body of the loop at %#x; fw2 3.9 forbids nested loops", m.addr, l.addr)
			}
		}
		p.pos = pos
	}
}

func want(o operand, k Kind, what string) (int, error) {
	if o.mem {
		return 0, fmt.Errorf("expected %s, found data operand %s", what, o.text)
	}
	if o.val.K != k {
		return 0, fmt.Errorf("expected %s, found %s", what, o.text)
	}
	return int(o.val.N), nil
}

// build turns operands into an isa.Inst. unknown is true when an operand
// depends on a symbol that is not defined yet.
func (p *pass) build(op *isa.Op, cc int, ops []operand, addr int) (isa.Inst, bool, error) {
	in := isa.Inst{Op: op, CC: cc}
	unknown := false
	for _, o := range ops {
		unknown = unknown || o.val.Unknown || o.inc.Unknown
	}
	n := func(k int, usage string) error {
		if len(ops) != k {
			return fmt.Errorf("%s: expected %s", op.Name, usage)
		}
		return nil
	}
	var err error
	acc := func(i int) int {
		if err != nil {
			return 0
		}
		var v int
		v, err = want(ops[i], KAcc, "an accumulator ($0 or $1)")
		return v
	}
	integer := func(i int) int {
		if err != nil {
			return 0
		}
		var v int
		v, err = want(ops[i], KInt, "an integer")
		return v
	}
	reg := func(i int) int {
		if err != nil {
			return 0
		}
		var v int
		v, err = want(ops[i], KAR, "an address register (ar0..ar7)")
		return v
	}
	sr := func(i int) int {
		if err != nil {
			return 0
		}
		var v int
		v, err = want(ops[i], KSR, "a special register (sr:N)")
		return v
	}
	usage := map[isa.Form]string{
		isa.FImm7: "$A, imm7", isa.FImm16: "$A, imm16", isa.FAcc2: "$dst, $src", isa.FMem: "$A, [addr] or [arN] or [arN]+k",
		isa.FMvar: "arN, imm16", isa.FArAcc: "arN, $A", isa.FAccAr: "$A, arN", isa.FAccSr: "$A, sr:N", isa.FSrAcc: "sr:N, $A",
		isa.FSrImm: "sr:N, imm16", isa.FIO: "$A, io:OFFSET", isa.FJr: "$0", isa.FNone: "no operands",
		isa.FPage: "n", isa.FImm: "imm16", isa.FMemX: "[addr] or [arN] or [arN]+k", isa.FAcc: "$A",
		isa.FIOInd: "$A, [arN] or [arN]+k", isa.FByte: "operand byte (fw2 3.11)",
	}
	wrap := func(e error) error {
		if e != nil && !strings.HasPrefix(e.Error(), op.Name+":") {
			return fmt.Errorf("%s: %w", op.Name, e)
		}
		return e
	}
	switch op.Form {
	case isa.FImm7, isa.FImm16:
		if err = n(2, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		in.A, in.Imm = acc(0), integer(1)
	case isa.FAcc2:
		if err = n(2, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		in.A, in.Src = acc(0), acc(1)
	case isa.FMem:
		if err = n(2, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		in.A = acc(0)
		m := ops[1]
		if err == nil && !m.mem {
			err = fmt.Errorf("expected a data operand, found %s", m.text)
		}
		in.Ind = m.ind
		if m.ind {
			in.Reg, in.Inc = int(m.val.N), int(m.inc.N)
		} else {
			in.Imm = int(m.val.N)
		}
	case isa.FMvar:
		if err = n(2, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		in.Reg, in.Imm = reg(0), integer(1)
	case isa.FArAcc:
		if err = n(2, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		in.Reg, in.A = reg(0), acc(1)
	case isa.FAccAr:
		if err = n(2, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		in.A, in.Reg = acc(0), reg(1)
	case isa.FAccSr:
		if err = n(2, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		in.A, in.N = acc(0), sr(1)
	case isa.FSrAcc:
		if err = n(2, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		in.N, in.A = sr(0), acc(1)
	case isa.FSrImm:
		if err = n(2, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		in.N, in.Imm = sr(0), integer(1)
	case isa.FIO:
		if err = n(2, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		in.A = acc(0)
		var off int
		if err == nil {
			off, err = want(ops[1], KIO, "an I/O address (io:OFFSET)")
		}
		if err == nil && off%4 != 0 {
			err = fmt.Errorf("I/O offset %#x is not a multiple of 4; io: takes the host byte offset (fw2 1, 3.7)", off)
		}
		in.Imm = off / 4
	case isa.FJump, isa.FJRel, isa.FRet:
		// cond:   op.cc $A[, target]
		// always: op [$A,] [target]
		hasTarget := op.Form != isa.FRet
		i := 0
		switch {
		case cc != isa.CondAlways:
			if len(ops) == 0 {
				return in, unknown, fmt.Errorf("%s: a conditional branch names the accumulator it tests", op.Name)
			}
			in.A = acc(0)
			i = 1
		case len(ops) > 0 && !ops[0].mem && ops[0].val.K == KAcc:
			in.A = acc(0)
			i = 1
		}
		rest := len(ops) - i
		if hasTarget && rest != 1 || !hasTarget && rest != 0 {
			if hasTarget {
				return in, unknown, fmt.Errorf("%s: expected [$A,] target", op.Name)
			}
			return in, unknown, fmt.Errorf("%s: expected [$A]", op.Name)
		}
		if hasTarget {
			t := integer(i)
			if op.Form == isa.FJump {
				in.Imm = t
			} else {
				in.Off = t - addr
			}
		}
	case isa.FJr:
		if err = n(1, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		in.A = acc(0)
		if err == nil && in.A != 0 {
			err = fmt.Errorf("only jr $0 is specified (fw2 3.8)")
		}
	case isa.FNone:
		err = n(0, usage[op.Form])
	case isa.FPage, isa.FImm, isa.FByte:
		if err = n(1, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		in.Imm = integer(0)
	case isa.FAcc:
		if err = n(1, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		in.A = acc(0)
	case isa.FIOInd:
		if err = n(2, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		in.A = acc(0)
		m := ops[1]
		if err == nil && !m.ind {
			err = fmt.Errorf("expected [arN] or [arN]+k (the register holds the I/O word address), found %s", m.text)
		}
		in.Ind, in.Reg, in.Inc = true, int(m.val.N), int(m.inc.N)
	case isa.FMemX:
		if err = n(1, usage[op.Form]); err != nil {
			return in, unknown, err
		}
		m := ops[0]
		if !m.mem {
			err = fmt.Errorf("expected a data operand, found %s", m.text)
		}
		in.Ind = m.ind
		if m.ind {
			in.Reg, in.Inc = int(m.val.N), int(m.inc.N)
		} else {
			in.Imm = int(m.val.N)
		}
	}
	return in, unknown, wrap(err)
}
