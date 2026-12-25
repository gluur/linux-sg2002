// Command bitas assembles BIT source into a CODA980 firmware file.
//
//	bitas [-o coda980.bin] [-l file.lst] [-m file.map] [-I dir]... [-D name=value]... [-probe [-force]] file.s
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"nanokvm-bitfw/asm"
)

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(s string) error { *m = append(*m, s); return nil }

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("bitas", flag.ContinueOnError)
	out := fs.String("o", "", "write the firmware `file` (fw1 section 2 format)")
	lst := fs.String("l", "", "write a listing `file`")
	mp := fs.String("m", "", "write a symbol map `file`")
	probe := fs.Bool("probe", false, "allow raw .word in code, for our own hardware probes; marks the image non-conforming")
	force := fs.Bool("force", false, "with -probe: allow writing a non-conforming image named coda980.bin")
	var incs, defs multi
	fs.Var(&incs, "I", "add an include `dir`")
	fs.Var(&defs, "D", "define `name=value` (value defaults to 1)")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "usage: bitas [flags] file.s\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	opt := asm.Options{Probe: *probe, IncludeDirs: incs, Defines: map[string]int64{}}
	for _, d := range defs {
		name, val, ok := strings.Cut(d, "=")
		v := int64(1)
		if ok {
			n, err := strconv.ParseInt(val, 0, 64)
			if err != nil {
				fmt.Fprintf(os.Stderr, "bitas: -D %s: %v\n", d, err)
				return 2
			}
			v = n
		}
		opt.Defines[name] = v
	}
	res, err := asm.Assemble(fs.Arg(0), opt)
	if err != nil {
		var errs asm.Errors
		if errors.As(err, &errs) {
			for _, d := range errs {
				fmt.Fprintln(os.Stderr, d)
			}
		} else {
			fmt.Fprintln(os.Stderr, "bitas:", err)
		}
		return 1
	}
	for _, d := range res.Warnings {
		fmt.Fprintln(os.Stderr, d)
	}
	if res.NonConforming {
		fmt.Fprintln(os.Stderr, "bitas: warning: NON-CONFORMING probe build: the image contains raw words in code")
	}
	if *out != "" {
		if res.NonConforming && filepath.Base(*out) == "coda980.bin" && !*force {
			fmt.Fprintln(os.Stderr, "bitas: refusing to write a non-conforming image as coda980.bin without -force")
			return 1
		}
		img, err := res.Image()
		if err != nil {
			fmt.Fprintln(os.Stderr, "bitas:", err)
			return 1
		}
		if err := os.WriteFile(*out, img, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "bitas:", err)
			return 1
		}
	}
	for _, f := range []struct {
		path  string
		write func(*os.File) error
	}{
		{*lst, func(w *os.File) error { return res.WriteListing(w) }},
		{*mp, func(w *os.File) error { return res.WriteMap(w) }},
	} {
		if f.path == "" {
			continue
		}
		w, err := os.Create(f.path)
		if err == nil {
			err = f.write(w)
			if cerr := w.Close(); err == nil {
				err = cerr
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "bitas:", err)
			return 1
		}
	}
	return 0
}
