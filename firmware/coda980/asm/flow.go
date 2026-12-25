package asm

import (
	"nanokvm-bitfw/isa"
)

// The static call graph, for two rules of fw2 that span routines: calls must
// not nest more than 16 deep (fw2 1, 9.10), and code called from a loop body
// must not run a loop (fw2 3.9, 9.9).
//
// A routine is the code reachable from a call target by fall-through and
// branches, without entering callees. The walk stops at an unconditional ret,
// reti or jump, and gives up (marks the routine incomplete) at jr, at data, and
// at targets it cannot place.

type routine struct {
	callees    []secAddr // call targets, in the order met
	sites      []*rec    // the call instruction for each callee
	loop       *rec      // a loop instruction in the routine, if any
	incomplete string    // why the walk could not see all of the routine
}

type flow struct {
	p     *pass
	index map[*Section]map[int]*rec
	rts   map[secAddr]*routine
	depth map[secAddr]int // -1 while being computed; -2 unbounded
}

func newFlow(p *pass) *flow {
	f := &flow{p: p, index: map[*Section]map[int]*rec{}, rts: map[secAddr]*routine{}, depth: map[secAddr]int{}}
	for s, h := range p.hist {
		m := map[int]*rec{}
		for i := range h {
			m[h[i].addr] = &h[i]
		}
		f.index[s] = m
	}
	return f
}

// place finds the instruction at a run address seen from section s: in s
// itself when the address lies in it, else in the boot section.
func (f *flow) place(s *Section, addr int) (secAddr, *rec) {
	if addr >= s.Base && addr < s.Base+len(s.Words) {
		return secAddr{s, addr}, f.index[s][addr]
	}
	boot := f.p.secs["boot"]
	return secAddr{boot, addr}, f.index[boot][addr]
}

func (f *flow) routine(k secAddr) *routine {
	if rt, ok := f.rts[k]; ok {
		return rt
	}
	rt := &routine{}
	f.rts[k] = rt
	seen := map[secAddr]bool{}
	work := []secAddr{k}
	for len(work) > 0 {
		at := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[at] {
			continue
		}
		seen[at] = true
		r := f.index[at.sec][at.addr]
		if r == nil || !r.ok || r.op == nil {
			if rt.incomplete == "" {
				rt.incomplete = "data or no instruction at a reachable address"
			}
			continue
		}
		in := r.in
		next := secAddr{at.sec, at.addr + r.words}
		fall := true
		switch r.op.Name {
		case "ret":
			fall = in.CC != isa.CondAlways
		case "reti":
			fall = false
		case "jr":
			if rt.incomplete == "" {
				rt.incomplete = "jr"
			}
			fall = false
		case "jump", "j":
			t := in.Imm
			if r.op.Name == "j" {
				t = at.addr + in.Off
			}
			tk, _ := f.place(at.sec, t)
			work = append(work, tk)
			fall = in.CC != isa.CondAlways
		case "call", "rcall":
			t := in.Imm
			if r.op.Name == "rcall" {
				t = at.addr + in.Off
			}
			tk, _ := f.place(at.sec, t)
			rt.callees = append(rt.callees, tk)
			rt.sites = append(rt.sites, r)
		case "loop":
			if rt.loop == nil {
				rt.loop = r
			}
		}
		if fall {
			if f.index[next.sec][next.addr] != nil {
				work = append(work, next)
			}
		}
	}
	return rt
}

// nest returns the most return-stack entries a call to k can hold at once,
// counting the call itself, or -2 when recursion makes it unbounded.
func (f *flow) nest(k secAddr) int {
	switch d, ok := f.depth[k]; {
	case ok && d == -1:
		return -2 // recursion
	case ok:
		return d
	}
	f.depth[k] = -1
	d := 1
	for _, c := range f.routine(k).callees {
		n := f.nest(c)
		if n == -2 {
			d = -2
			break
		}
		d = max(d, 1+n)
	}
	f.depth[k] = d
	return d
}

// loopVia reports a loop reachable through calls from k, or why it cannot
// tell.
func (f *flow) loopVia(k secAddr, seen map[secAddr]bool) (*rec, string) {
	if seen[k] {
		return nil, ""
	}
	seen[k] = true
	rt := f.routine(k)
	if rt.loop != nil {
		return rt.loop, ""
	}
	why := rt.incomplete
	for _, c := range rt.callees {
		l, w := f.loopVia(c, seen)
		if l != nil {
			return l, ""
		}
		if why == "" {
			why = w
		}
	}
	return nil, why
}

func (p *pass) checkFlow() {
	f := newFlow(p)
	pos := p.pos
	defer func() { p.pos = pos }()

	// Call depth.
	worst, worstAt := 0, (*rec)(nil)
	recursive := false
	for _, c := range p.calls {
		r := f.index[c.sec][c.addr]
		if r == nil || !r.ok {
			continue
		}
		t := r.in.Imm
		if r.op.Name == "rcall" {
			t = c.addr + r.in.Off
		}
		tk, _ := f.place(c.sec, t)
		switch n := f.nest(tk); {
		case n == -2 && !recursive:
			recursive = true
			p.pos = r.pos
			p.warnf("%s: recursion makes the call depth unbounded; fw2 forbids nesting calls more than %d deep (sections 1, 9.10)", r.op.Name, isa.StackSize)
		case n > worst:
			worst, worstAt = n, r
		}
	}
	if worst > isa.StackSize {
		p.pos = worstAt.pos
		p.errorf("%s: the calls from here nest %d deep; fw2 forbids more than %d (sections 1, 9.10)", worstAt.op.Name, worst, isa.StackSize)
	}

	// Loops reached through a call from a loop body.
	for _, l := range p.loops {
		for _, c := range p.calls {
			if c.sec != l.sec || c.addr < l.addr+2 || c.addr > l.end {
				continue
			}
			r := f.index[c.sec][c.addr]
			if r == nil || !r.ok {
				continue
			}
			t := r.in.Imm
			if r.op.Name == "rcall" {
				t = c.addr + r.in.Off
			}
			tk, _ := f.place(c.sec, t)
			p.pos = r.pos
			switch lr, why := f.loopVia(tk, map[secAddr]bool{}); {
			case lr != nil:
				p.errorf("%s inside the loop body at %#x reaches the loop at %#x; fw2 3.9 forbids nested loops, also through a call", r.op.Name, l.addr, lr.addr)
			case why != "":
				p.warnf("%s inside the loop body at %#x: bitas cannot see all the called code (%s), and it must not run a loop (fw2 3.9)", r.op.Name, l.addr, why)
			}
		}
	}
}
