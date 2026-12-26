#!/usr/bin/env python3
"""Rebuild the portable .myx images from the module sources.

For each module the script derives the entry symbol, target and object list from
the existing image, then rebuilds the module object and the image with the fork
toolchain's linker-direct `-myosout` mode.  `-trimpath` and repo-relative
`-ldflags` paths are used so the rebuilt images contain no local absolute build
paths (the old images embedded the build machine's path in build info/rodata).

Usage:
    python3 research/verify/rebuild-portable-images.py [mod ...]
Run from the repository root.  Requires research/toolchain/go (fork toolchain).
"""
import hashlib
import os
import shutil
import struct
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(HERE))
GO = os.environ.get('GO', os.path.join(ROOT, 'research', 'toolchain', 'go', 'bin', 'go'))
if not os.path.exists(GO) and os.path.exists(GO + '.exe'):
    GO += '.exe'
BUILD = os.path.join(ROOT, 'research', 'proto', 'build')
OLD = os.path.join(ROOT, 'research', 'verify', 'tmp', 'old-images')
DIRECT = os.path.join(ROOT, 'research', 'verify', 'tmp', 'direct')
os.makedirs(OLD, exist_ok=True)
os.makedirs(DIRECT, exist_ok=True)

PORTABLE = ('mod8 mod30 mod31 mod32 mod14 mod33 mod35 mod36 mod37 mod38 mod39 mod40 '
            'mod41 mod42 mod44 mod45 mod46 mod47 mod51 mod52 mod53 mod54 mod55 mod56 '
            'mod57 mod58 mod59 mod60 mod61 mod62 mod63 mod64 mod65 mod66 mod67 mod68 '
            'mod69 mod70 mod71 mod72 mod73 mod74 mod75 mod76 mod77 mod78 mod79a mod79b '
            'mod80 mod81 mod84 mod86 mod87 mod88 mod89 mod90 mod91 mod92 mod93 mod94 '
            'mod85a mod85b').split()

# name, prog dir, object, entry, target, metadata GOOS
TARGETED = [
    ('mod14-win', 'prog14', 'mod14-win.o', 'myos/mod14.MaxInt', 'windows/amd64', 'windows'),
    ('mod14-linux-target', 'prog14', 'mod14-linux.o', 'myos/mod14.MaxInt', 'linux/amd64', 'linux'),
    ('mod82-win-target', 'prog82', 'mod82-win.o', 'myos/mod82.Run', 'windows/amd64', 'windows'),
    ('mod82-linux-target', 'prog82', 'mod82-linux.o', 'myos/mod82.Run', 'linux/amd64', 'linux'),
]


def parse_image(path):
    b = open(path, 'rb').read()
    off = 28
    _, _, _, _, entry = struct.unpack_from('<IIIII', b, 8)
    syms = []
    target = ''
    while off + 8 <= len(b):
        tag, n = struct.unpack_from('<II', b, off)
        p = b[off + 8:off + 8 + n]
        off += 8 + n
        if tag == 2:
            ln = struct.unpack_from('<I', p, 0)[0]
            syms.append(p[4:4 + ln].decode(errors='replace'))
        elif tag == 5:
            ln = struct.unpack_from('<I', p, 0)[0]
            target = p[4:4 + ln].decode(errors='replace')
    return target, syms[entry], syms


def go_env(goos):
    env = dict(os.environ)
    env.update({
        'GOTOOLCHAIN': 'local', 'GOPROXY': 'off', 'GO111MODULE': 'on',
        'GOOS': goos, 'GOARCH': 'amd64', 'CGO_ENABLED': '0',
        'GOTMPDIR': os.path.join(ROOT, 'research', 'verify', '.tmp'),
        'GOCACHE': os.path.join(ROOT, 'research', 'verify', '.cache'),
    })
    return env


def run(cmd, env, cwd=None):
    r = subprocess.run(cmd, env=env, cwd=cwd, capture_output=True, text=True)
    if r.returncode != 0:
        raise RuntimeError(' '.join(cmd) + '\n' + (r.stdout + r.stderr)[-800:])


def pkg_map(src):
    """Map object base name (package path without slashes) to Go package path.

    Returns (map, root_has_go); prog44 has its module package at the module root
    (package main) instead of a named subdirectory.
    """
    m = {}
    root_has_go = False
    for root, dirs, files in os.walk(src):
        rel = os.path.relpath(root, src)
        if rel == '.':
            if any(f.endswith('.go') for f in files):
                root_has_go = True
            continue
        if rel == 'main' or rel.startswith('main' + os.sep):
            continue
        if any(f.endswith('.go') for f in files):
            m[rel.replace(os.sep, '').replace('/', '')] = 'myos/' + rel.replace(os.sep, '/')
    return m, root_has_go


def build(name, prog, obj, entry, target, goos):
    src = os.path.join(ROOT, 'research', 'proto', prog)
    pmap, root_has_go = pkg_map(src)
    # Object list: primary object plus any extra *nested* myos/* package
    # objects (for example mod67/mod67sub). A module package that merely shares
    # the module name with another prog directory (prog79a/mod79 ->
    # mod79a-linux.o) is covered by the primary object and must not be linked
    # twice.
    def pkg_of(o):
        base = o[:-len('-linux.o')] if o.endswith('-linux.o') else o[:-len('-win.o')]
        if base in pmap:
            return pmap[base]
        if len(pmap) == 1:
            return next(iter(pmap.values()))
        if len(pmap) == 0 and root_has_go:
            return '.'
        raise RuntimeError('cannot derive package for %s in %s (pkgs=%s)' % (o, prog, pmap))

    objs = [obj]
    primary_pkg = pkg_of(obj)
    if target == 'portable':
        old = os.path.join(OLD, name + '-meta.myx')
        if os.path.exists(old):
            _, _, syms = parse_image(old)
            for pkg in sorted({s.split('.')[0] for s in syms if s.startswith('myos/')}):
                cand = pkg[len('myos/'):].replace('/', '') + '-linux.o'
                if cand not in objs and pkg != primary_pkg:
                    objs.append(cand)
    objarg = ','.join('../build/' + o for o in objs)
    outimg = '../build/' + name + '-meta.myx'
    meta = os.path.join(DIRECT, name + '-meta')
    mainpkg = './main' if os.path.isdir(os.path.join(src, 'main')) else '.'
    env = go_env(goos)
    # 1) module object(s): derive each package path from its directory.
    for o in objs:
        pkg = pkg_of(o)
        if pkg == '.':
            # prog44's module is the root main package: `go build -o` would
            # produce an executable, so compile the Go object directly.
            gofiles = sorted(f for f in os.listdir(src) if f.endswith('.go') and not f.endswith('_test.go'))
            run([GO, 'tool', 'compile', '-p', 'main', '-trimpath', ROOT, '-l', '-pack', '-o', '../build/' + o] + gofiles, env, cwd=src)
        else:
            run([GO, 'build', '-trimpath', '-gcflags=all=-l', '-o', '../build/' + o, pkg], env, cwd=src)
    # 2) link metadata exe and emit .myx in the same link.
    # `-myosmoduleobjs` files are opaque to the go build cache, so derive a
    # deterministic link build ID from the objects/entry/target; this both
    # forces a relink when the objects change and keeps image hashes
    # reproducible for identical sources.
    objhash = hashlib.sha256()
    for o in objs:
        objhash.update(o.encode())
        objhash.update(hashlib.sha256(open(os.path.join(BUILD, o), 'rb').read()).hexdigest().encode())
    objhash.update(entry.encode())
    objhash.update(target.encode())
    buildid = objhash.hexdigest()[:32]
    out = os.path.join(BUILD, name + '-meta.myx')
    force = not os.path.exists(out)
    ld = ('-buildid=' + buildid + ' -myosout=' + outimg + ' -myosmoduleobjs=' + objarg +
          ' -myosentry=' + entry + ' -myostarget=' + target)
    cmd = [GO, 'build', '-trimpath', '-gcflags=all=-l', '-ldflags=' + ld, '-o', meta, mainpkg]
    if force:
        cmd.insert(2, '-a')
    run(cmd, env, cwd=src)
    data = open(out, 'rb').read()
    print('OK %-24s %s %s sha256=%s' % (name, entry, objs, hashlib.sha256(data).hexdigest()), flush=True)


def main():
    mods = sys.argv[1:] or (PORTABLE + [t[0] for t in TARGETED])
    # Keep a copy of the old images for entry/object derivation and rollback.
    for m in mods:
        p = os.path.join(BUILD, m + '-meta.myx')
        old = os.path.join(OLD, m + '-meta.myx')
        if os.path.exists(p) and not os.path.exists(old):
            shutil.copy2(p, old)
    done = 0
    for m in mods:
        if m in [t[0] for t in TARGETED]:
            t = next(t for t in TARGETED if t[0] == m)
            build(*t)
        else:
            old = os.path.join(OLD, m + '-meta.myx')
            if not os.path.exists(old):
                print('MISSING old image for', m)
                continue
            target, entry, _ = parse_image(old)
            build(m, 'prog' + m[3:], m + '-linux.o', entry, target, 'linux')
        done += 1
    print('done %d/%d' % (done, len(mods)))
    # Refresh the hash list for the 62 portable images.
    lines = []
    for m in PORTABLE:
        p = os.path.join(BUILD, m + '-meta.myx')
        if os.path.exists(p):
            lines.append(hashlib.sha256(open(p, 'rb').read()).hexdigest() + '  ' + m + '-meta.myx')
    hl = os.path.join(ROOT, 'research', 'verify', 'portable-image-hashes.txt')
    open(hl, 'w', encoding='utf-8', newline='\n').write('\n'.join(lines) + '\n')
    print('updated', hl, len(lines), 'entries')


if __name__ == '__main__':
    main()
