#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-2.0-only
"""Look for instructions that the C906 does not have, or that need a look.

usage: isa_scan.py [--selftest] file...        (ELF: vmlinux, *.ko, vdso)

Disassembles with llvm-objdump, limited to rv64gc with Zicsr and Zifencei.
Every word it cannot decode is reported, so vector 1.0, Zba, Zbb, compressed
Zcb and the like all show up, whatever the file says about itself. The words
of the T-Head cache instructions and of vector 0.7 state saving are known.
"""
import collections
import os
import re
import subprocess
import sys
import tempfile

ON = '+m,+a,+f,+d,+c,+zicsr,+zifencei'
KNOWN = {0x01b0000b: 'th.sync.is', 0x02b5000b: 'th.dcache.cipa a0',
         0x0295000b: 'th.dcache.cpa a0', 0x003072d7: 'v0.7 vsetvli',
         0x8072fe57: 'v0.7 vsetvl'}
for r in (0, 8, 16, 24):
    KNOWN[0x02050027 | r << 7] = f'v0.7 vsb.v v{r}'
    KNOWN[0x12050007 | r << 7] = f'v0.7 vlb.v v{r}'
FP = re.compile(r'^(c\.)?f(?!ence)[a-z]')
LINE = re.compile(r'^\s*[0-9a-f]+: ([0-9a-f ]+)\t(\S+)')  # bytes, low first
# Data in .head.text: the boot image header and the PE/COFF header.
HEADER = {'_start', 'pe_head_start', 'coff_header', 'optional_header',
          'extra_header_fields', 'section_table'}


def scan(path):
    with tempfile.TemporaryDirectory() as d:
        # Without the attributes section, only ON says what may be decoded.
        t = os.path.join(d, 'f')
        subprocess.run(['llvm-objcopy', '--remove-section=.riscv.attributes',
                        path, t], check=True)
        out = subprocess.run(
            ['llvm-objdump', '-d', '-M', 'no-aliases', '--mattr=' + ON, t],
            check=True, capture_output=True, text=True).stdout
    total, known, bad, fp, func = 0, collections.Counter(), [], set(), ''
    for line in out.splitlines():
        if line.endswith('>:'):
            func = line.split('<')[-1][:-2]
        m = LINE.match(line)
        if not m or func in HEADER:
            continue
        total += 1
        word = int.from_bytes(bytes.fromhex(m[1]), 'little')
        if m[2] == '<unknown>':
            if word in KNOWN:
                known[KNOWN[word]] += 1
            else:
                bad.append((func, hex(word)))
        elif FP.match(m[2]):
            fp.add(func)
    return total, known, bad, fp


def selftest():
    src = ('void f(int*a,int*b,long i){asm volatile("vsetvli t0,a0,e32,m1,ta,ma;'
           'sh1add a0,a0,a1;clz a0,a0;c.zext.b a0;th.mula a0,a0,a0");}')
    with tempfile.TemporaryDirectory() as d:
        c, o = d + '/a.c', d + '/a.o'
        open(c, 'w').write(src)
        subprocess.run(['clang', '--target=riscv64-linux-gnu', '-O2', '-c', c,
                        '-march=rv64gcv_zba_zbb_zcb_xtheadmac', '-o', o],
                       check=True)
        _, _, bad, _ = scan(o)
        print('selftest: 5 foreign instructions,', len(bad), 'found')
        return len(bad) == 5


args = sys.argv[1:]
fail = 0
if args and args[0] == '--selftest':
    args.pop(0)
    fail |= not selftest()
n, tot, allk, fpf = 0, 0, collections.Counter(), {}
for a in args:
    total, known, bad, fp = scan(a)
    n, tot = n + 1, tot + total
    allk += known
    if fp:
        fpf[os.path.basename(a)] = sorted(fp)
    if bad or not total:
        fail = 1
        print('FAIL', a, total, 'instructions, unknown:', bad[:10], len(bad))
print(f'{n} files, {tot} instructions')
print('T-Head words:', dict(allk))
print('functions with floating point:', fpf)
print('isa scan', 'FAILED' if fail else 'passed')
sys.exit(fail)
