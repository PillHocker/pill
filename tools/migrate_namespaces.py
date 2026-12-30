#!/usr/bin/env python3
"""Migrate Pill source files and inline Go test snippets to Stage 2 Milestone 3 namespaces & privacy.

1. Makes struct fields in compiler/**/*.pill and stdlib/**/*.pill explicitly `pub` unless already `pub`/`priv`.
2. Rewrites bare `import <mod>` statements in compiler/main.pill, stdlib/**/*.pill, examples/*.pill,
   benchmarks/hashmap_group.pill, and bootstrap/*_test.go inline Pill sources to `import <mod> { * }`.
3. Synthesizes exact cycle-free `import <mod> { * }` headers for every compiler/**/*.pill submodule.
"""
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[1]


def add_pub_to_struct_fields(text: str) -> str:
    lines = text.splitlines(keepends=True)
    out = []
    in_struct = False
    depth = 0
    for line in lines:
        stripped = line.strip()
        if not in_struct:
            if re.match(r'^(?:pub\s+)?struct\s+[A-Za-z_][A-Za-z0-9_]*', stripped) and '{' in stripped and '}' not in stripped:
                in_struct = True
                depth = stripped.count('{') - stripped.count('}')
            out.append(line)
            continue
        depth += stripped.count('{') - stripped.count('}')
        if depth <= 0:
            in_struct = False
            out.append(line)
            continue
        # Match a field line: `<indent>name: Type` (not starting with pub/priv/comment)
        m = re.match(r'^(\s+)([A-Za-z_][A-Za-z0-9_]*)(\s*:\s*.+)$', line)
        if m and not m.group(2) in ('pub', 'priv') and not stripped.startswith('//'):
            out.append(f"{m.group(1)}pub {m.group(2)}{m.group(3)}\n" if line.endswith('\n') else f"{m.group(1)}pub {m.group(2)}{m.group(3)}")
        else:
            out.append(line)
    return ''.join(out)


def upgrade_bare_imports(text: str) -> str:
    def repl(m):
        indent, mod = m.group(1), m.group(2)
        if mod == 'c':
            return m.group(0)
        return f"{indent}import {mod} {{ * }}"
    return re.sub(r'^([ \t]*)import ([A-Za-z_][A-Za-z0-9_.]*)[ \t]*$', repl, text, flags=re.M)


def migrate_compiler_modules():
    comp = ROOT / 'compiler'
    files = sorted(comp.rglob('*.pill'))
    # First add `pub ` to struct fields and upgrade main.pill imports
    for f in files:
        txt = f.read_text(encoding='utf-8')
        txt = add_pub_to_struct_fields(txt)
        if f.name == 'main.pill':
            txt = upgrade_bare_imports(txt)
        f.write_text(txt, encoding='utf-8', newline='\n')

    # Compute exact top-level symbol -> owning module (excluding support/core_linux.pill)
    def mod_name(p: Path) -> str:
        rel = p.relative_to(comp).with_suffix('')
        return '.'.join(rel.parts)

    defs = {}
    for f in files:
        mn = mod_name(f)
        if mn == 'support.core_linux':
            continue
        txt = f.read_text(encoding='utf-8')
        for m in re.finditer(r'^(?:pub\s+)?(?:extern\s+(?:"[^"]*"\s+)?(?:from\s+"[^"]*"\s+)?)?(?:pea\s+)?(?:fn|struct|enum|const)\s+([A-Za-z_][A-Za-z0-9_]*)', txt, re.M):
            defs.setdefault(m.group(1), []).append(mn)

    edges = {}
    for f in files:
        mn = mod_name(f)
        if mn == 'main' or mn == 'support.core_linux':
            continue
        txt = f.read_text(encoding='utf-8')
        # Strip any prior auto-generated imports header
        txt_clean = re.sub(r'^import [A-Za-z_][A-Za-z0-9_.]* \{ \* \}\n', '', txt, flags=re.M)
        no_cmt = re.sub(r'//.*', '', txt_clean)
        no_str = re.sub(r'"(?:\\.|[^"\\])*"', '', no_cmt)
        toks = set(re.findall(r'\b[A-Za-z_][A-Za-z0-9_]*\b', no_str))
        deps = set()
        for sym, owners in defs.items():
            if len(owners) == 1 and owners[0] != mn and sym in toks:
                deps.add(owners[0])
        edges[mn] = sorted(deps)
        if deps:
            header = ''.join(f'import {d} {{ * }}\n' for d in sorted(deps))
            # Insert after leading comment block
            lines = txt_clean.splitlines(keepends=True)
            ins = 0
            while ins < len(lines) and (lines[ins].lstrip().startswith('//') or lines[ins].strip() == ''):
                ins += 1
            new_txt = ''.join(lines[:ins]) + header + '\n' + ''.join(lines[ins:])
            f.write_text(new_txt, encoding='utf-8', newline='\n')
        else:
            f.write_text(txt_clean, encoding='utf-8', newline='\n')

    # Verify zero cycles!
    index, stack, on_stack, low, idx_map, sccs = 0, [], set(), {}, {}, []
    def sc(v):
        nonlocal index
        idx_map[v] = low[v] = index
        index += 1
        stack.append(v)
        on_stack.add(v)
        for w in edges.get(v, []):
            if w not in idx_map:
                sc(w)
                low[v] = min(low[v], low[w])
            elif w in on_stack:
                low[v] = min(low[v], idx_map[w])
        if low[v] == idx_map[v]:
            comp_scc = []
            while True:
                w = stack.pop()
                on_stack.remove(w)
                comp_scc.append(w)
                if w == v:
                    break
            if len(comp_scc) > 1:
                sccs.append(sorted(comp_scc))
    for v in edges:
        if v not in idx_map:
            sc(v)
    print(f"compiler/ migrated ({len(edges)} submodules). Cycles: {sccs}")
    assert not sccs, f"Cycles remain in compiler/: {sccs}"


def migrate_stdlib_examples_tests():
    for folder in ('stdlib', 'examples'):
        for f in sorted((ROOT / folder).rglob('*.pill')):
            txt = f.read_text(encoding='utf-8')
            new = txt
            if folder == 'stdlib':
                new = add_pub_to_struct_fields(new)
            new = upgrade_bare_imports(new)
            if new != txt:
                f.write_text(new, encoding='utf-8', newline='\n')

    hm = ROOT / 'benchmarks' / 'hashmap_group.pill'
    if hm.exists():
        txt = hm.read_text(encoding='utf-8')
        new = upgrade_bare_imports(txt)
        if new != txt:
            hm.write_text(new, encoding='utf-8', newline='\n')

    # Migrate inline Pill imports inside bootstrap/*_test.go (skip our new m3 test if present)
    go_updated = 0
    for f in sorted((ROOT / 'bootstrap').glob('*_test.go')):
        if f.name == 'stage2_m3_namespaces_test.go':
            continue
        txt = f.read_text(encoding='utf-8')
        def repl_pill_imp(m):
            prefix, mod = m.group(1), m.group(2)
            # Skip Go import lines (which always have quotes) and C header imports
            if mod in ('c',):
                return m.group(0)
            return f"{prefix}import {mod} {{ * }}"
        new = re.sub(r'^([ \t]*|`|"|src := `|okSrc := `|privMutSrc := `|privLitSrc := `|stdlibSrc := `|rtSrc := `|header := `|oobSrc := `)import ((?:std\.[A-Za-z0-9_.]+)|secret|math)[ \t]*$', repl_pill_imp, txt, flags=re.M)
        # Also catch `src: `import std.alloc.vec` and `runMode("...", `import ...`
        new = re.sub(r'(`)import ((?:std\.[A-Za-z0-9_.]+)|secret|math)([ \t]*\r?$)', r'\1import \2 { * }\3', new, flags=re.M)
        if new != txt:
            f.write_text(new, encoding='utf-8', newline='\n')
            go_updated += 1
    print(f"Updated stdlib/, examples/, benchmarks/hashmap_group.pill, and {go_updated} Go test files.")


if __name__ == '__main__':
    migrate_compiler_modules()
    migrate_stdlib_examples_tests()
