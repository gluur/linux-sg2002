package asm

import (
	"fmt"
	"io"
	"strings"
)

func (r *Result) header(w io.Writer, what string) {
	fmt.Fprintf(w, "; bitas %s\n", what)
	if r.NonConforming {
		fmt.Fprintf(w, "; NON-CONFORMING (probe build): raw words in code\n")
	} else if r.Probe {
		fmt.Fprintf(w, "; assembled with -probe\n")
	}
}

// WriteListing writes one line per source line: section, run address, the
// words emitted and the source text. Addresses are program-memory word
// addresses (data addresses in payloads).
func (r *Result) WriteListing(w io.Writer) error {
	r.header(w, "listing")
	for _, l := range r.Listing {
		text := strings.TrimRight(l.Text, " \t")
		if len(l.Words) == 0 {
			fmt.Fprintf(w, "%-8s %4s  %-15s %s\n", "", "", "", text)
			continue
		}
		for i := 0; i < len(l.Words); i += 3 {
			end := min(i+3, len(l.Words))
			var ws []string
			for _, x := range l.Words[i:end] {
				ws = append(ws, fmt.Sprintf("%04x", x))
			}
			t := ""
			if i == 0 {
				t = text
			}
			fmt.Fprintf(w, "%-8s %04x  %-15s %s\n", l.Sec.Name, l.Addr+i, strings.Join(ws, " "), t)
		}
	}
	return nil
}

// WriteMap writes the sections (run address, file offset, length) and every
// symbol.
func (r *Result) WriteMap(w io.Writer) error {
	r.header(w, "map")
	fmt.Fprintf(w, "\n; sections: name kind run-address file-offset(bytes) length(words) order\n")
	for _, s := range r.Sections {
		fmt.Fprintf(w, "%-16s %-8s %#06x %#08x %6d %s\n", s.Name, s.Kind, s.Base, 2*s.FileOff, len(s.Words), s.Order)
	}
	fmt.Fprintf(w, "\n; symbols: name value kind section\n")
	for _, s := range r.Symbols {
		kind := "equ"
		if s.Label {
			kind = "label"
		} else if s.setOnly() {
			kind = "set"
		}
		sec := ""
		if s.Label {
			sec = s.Sec
		}
		fmt.Fprintf(w, "%-24s %-10s %-6s %s\n", s.Name, s.Value, kind, sec)
	}
	return nil
}
