#!/usr/bin/env python3
# SPDX-License-Identifier: BSD-3-Clause
"""Check boot.sd against what the U-Boot on the NanoKVM cards needs.

usage: check_bootsd.py boot.sd board System.map
"""
import hashlib
import struct
import sys
import zlib


def fdt(b):
    """Parse a flattened device tree to nested dicts."""
    off_s, off_n = struct.unpack('>II', b[8:12] + b[12:16])
    p, stack, root = off_s, [], None
    while True:
        t, = struct.unpack('>I', b[p:p + 4])
        p += 4
        if t == 1:
            e = b.index(b'\0', p)
            n = {}
            if stack:
                stack[-1][b[p:e].decode()] = n
            else:
                root = n
            stack.append(n)
            p = (e + 4) & ~3
        elif t == 2:
            stack.pop()
        elif t == 3:
            ln, no = struct.unpack('>II', b[p:p + 8])
            e = b.index(b'\0', off_n + no)
            stack[-1][b[off_n + no:e].decode()] = b[p + 8:p + 8 + ln]
            p = (p + 8 + ln + 3) & ~3
        elif t == 9:
            return root


def num(v):
    return int.from_bytes(v, 'big')


bad = 0


def check(name, got, ok, want):
    global bad
    bad |= not ok
    print(f"{'ok  ' if ok else 'FAIL'} {name}: {got} (needs {want})")


path, board, smap = sys.argv[1:]
raw = open(path, 'rb').read()
f = fdt(raw)
img = f['images']
conf = 'config-' + board
check('configurations', list(f['configurations']),
      list(f['configurations']) == [conf], conf)
c = f['configurations'][conf]
k, r, d = (img[c[x].rstrip(b'\0').decode()] for x in
           ('kernel', 'ramdisk', 'fdt'))
check('kernel load', hex(num(k['load'])), num(k['load']) == 0x80200000,
      '0x80200000')
check('kernel entry', hex(num(k['entry'])), num(k['entry']) == 0x80200000,
      '0x80200000')
check('kernel compression', k['compression'], k['compression'] == b'none\0',
      'none')
check('boot.sd size', len(raw), len(raw) <= 16 << 20, 'at most 16777216')
syms = {l.split()[2]: int(l.split()[0], 16) for l in open(smap)}
start = syms.get('_start', syms.get('_stext'))
mem = syms['_end'] - start
check('kernel in memory, with bss', mem, max(mem, len(k['data'])) <= 22 << 20,
      'at most 23068672, below boot.sd at 0x81800000')
for name, n in (('kernel', k), ('ramdisk', r), ('fdt', d)):
    h = next(v for q, v in n.items() if q.startswith('hash'))
    algo = h['algo'].rstrip(b'\0').decode()
    val = (struct.pack('>I', zlib.crc32(n['data'])) if algo == 'crc32'
           else hashlib.new(algo, n['data']).digest())
    check(f'{name} {algo}', val.hex()[:16], val == h['value'], 'its own data')

t = fdt(d['data'])


def find(n, want, pre=''):
    for q, v in n.items():
        if isinstance(v, dict):
            if want(q, v):
                yield pre + '/' + q, v
            yield from find(v, want, pre + '/' + q)


rm = t['reserved-memory']
ion = [v for q, v in find(rm, lambda q, v: 'ion' in q)]
check('ion size', [hex(num(v['size'])) for v in ion],
      len(ion) == 1 and num(ion[0]['size']) == 75 << 20, '0x4b00000')
fb = [v for q, v in find(rm, lambda q, v: 'fb' in q)]
rng = [tuple(num(v['alloc-ranges'][i:i + 8]) for i in (0, 8)) for v in fb]
check('boot picture', [tuple(map(hex, x)) for x in rng],
      rng == [(0x8ab30000, 8000 << 10)], '0x8ab30000, 0x7d0000')
top = 0x8fe00000
check('ion place, below the 2 MB of the second core',
      hex(top - num(ion[0]['size'])), top - num(ion[0]['size']) == 0x8b300000,
      '0x8b300000; the kernel allocates it at boot')
m = next(v for q, v in find(t, lambda q, v: q.startswith('memory@')))
check('memory', [hex(num(m['reg'][i:i + 8])) for i in (0, 8)],
      num(m['reg'][:8]) == 0x80000000 and num(m['reg'][8:]) == 0xfe00000,
      '0x80000000, 0xfe00000')
sd = [v for q, v in find(t, lambda q, v: v.get('compatible') ==
                         b'cvitek,cv181x-sd\0')]
check('SD card clock', [num(v['max-frequency']) for v in sd],
      len(sd) == 1 and num(sd[0]['max-frequency']) == 25000000, 25000000)
sys.exit(bad)
