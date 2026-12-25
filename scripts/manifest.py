#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-2.0-only
"""Print the manifest of a release. Called by release.sh."""
import hashlib
import json
import os
import subprocess
import sys

top, work, out, name, version, commit = sys.argv[1:]


def lines(path):
    with open(os.path.join(top, path)) as f:
        return [l.split() for l in f if l.strip() and l[0] != '#']


def sha(path):
    with open(path, 'rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def first(path):
    with open(os.path.join(work, path)) as f:
        return f.read().strip()


gcc = os.environ['COMPILER'] == 'gcc'
cc = os.path.join(work, 'tc', *(
    ('riscv64-linux-x86_64', 'bin', 'riscv64-unknown-linux-gnu-gcc') if gcc
    else ('llvm-18.1.8-x86_64', 'bin', 'clang')))
sets = ['build', 'linux', 'osdrv']
if not gcc:
    sets += ['clang/linux', 'clang/osdrv']
patches = {f'patches/{d}/{p}': sha(os.path.join(top, 'patches', d, p))
           for d in sets for p in sorted(os.listdir(os.path.join(top, 'patches', d)))}
release = first('out/include/config/kernel.release')
json.dump({
    'name': name,
    'version': version,
    'kernel': release.split('-')[0],
    'kernel_release': release,
    'board': 'sg2002_licheervnano_sd',
    'repository': 'https://github.com/gluur/linux-sg2002',
    'commit': commit,
    'sources': {n: {'url': u, 'commit': c} for n, u, c in lines('sources.conf')},
    'compiler': subprocess.run([cc, '--version'], check=True, text=True,
                               stdout=subprocess.PIPE).stdout.splitlines()[0],
    'downloads': {f: s for f, s, _ in lines('downloads.lock')
                  if not f.endswith(('.xz', '.gz')) or f.startswith('go')
                  or gcc == ('gcc' in f)},
    'patches': patches,
    'firmware': {f: {'sha256': s, 'url': u} for f, s, u in lines('firmware.lock')},
    'files': {f: {'size': os.path.getsize(os.path.join(out, f)),
                  'sha256': sha(os.path.join(out, f))}
              for f in sorted(os.listdir(out))},
}, sys.stdout, indent=2)
print()
