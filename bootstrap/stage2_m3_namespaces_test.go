package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runNsCheckFail(t *testing.T, pillc, workDir, srcPath, wantSubstr string) {
	t.Helper()
	cmd := exec.Command(pillc, "check", srcPath)
	cmd.Dir = workDir
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected pillc check failure containing %q, but succeeded\nsource:\n%s\noutput:\n%s", wantSubstr, mustReadFile(t, srcPath), string(out))
	}
	if !strings.Contains(string(out), wantSubstr) {
		t.Fatalf("expected error containing %q, got:\n%s", wantSubstr, string(out))
	}
}

func runWinAndLinuxElf(t *testing.T, pillc, workDir, srcPath, tag string) {
	t.Helper()
	dir := filepath.Dir(srcPath)

	// 1. Windows MIR
	winBin := filepath.Join(dir, tag+"_win.exe")
	cmd := exec.Command(pillc, "build", srcPath, "-o", winBin)
	cmd.Dir = workDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s windows MIR build failed: %v\n%s", tag, err, string(out))
	}
	if out, err := exec.Command(winBin).CombinedOutput(); err != nil {
		t.Fatalf("%s windows MIR run failed: %v\n%s", tag, err, string(out))
	}

	// 2. Windows --ast
	astBin := filepath.Join(dir, tag+"_ast.exe")
	code, _, stderr := runAstWin(t, pillc, workDir, srcPath, astBin)
	if code != 0 {
		t.Fatalf("%s windows --ast run exited %d (stderr: %s)", tag, code, stderr)
	}

	// 3. Linux ELF64 via WSL
	if _, err := exec.LookPath("wsl"); err != nil {
		t.Logf("WSL unavailable; skipping Linux %s check", tag)
		return
	}
	elfPath := filepath.Join(dir, tag+".elf")
	lcmd := exec.Command(pillc, "build", "--target=linux", srcPath, "-o", elfPath)
	lcmd.Dir = workDir
	if out, err := lcmd.CombinedOutput(); err != nil {
		t.Fatalf("%s linux build failed: %v\n%s", tag, err, string(out))
	}
	wslBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(elfPath, "\\", "/")).Output()
	if err != nil {
		t.Fatalf("wslpath failed: %v", err)
	}
	wslElf := strings.TrimSpace(string(wslBytes))
	script := "f=$(mktemp)\ncp '" + wslElf + "' \"$f\"\nchmod +x \"$f\"\nset +e\n\"$f\"\nrc=$?\nrm -f \"$f\"\necho EXIT=$rc\n"
	rcmd := exec.Command("wsl", "bash", "-s")
	rcmd.Stdin = strings.NewReader(script)
	rout, err := rcmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s linux ELF64 run failed: %v\n%s", tag, err, string(rout))
	}
	if !strings.Contains(string(rout), "EXIT=0") {
		t.Fatalf("%s linux ELF64 binary expected EXIT=0, got:\n%s", tag, string(rout))
	}
}

func TestStage2NamespacesWinLinuxAndAst(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	write("common.pill", `
pub const BASE: i64 = 100

pub struct Triple {
    pub a: i64,
    pub b: i64,
    pub c: i64,
}

pub fn mix(x: i64) -> i64 {
    return x * 3 + BASE
}
`)

	write("left.pill", `
import common

pub fn calc_left(x: i64) -> i64 {
    return common.mix(x) + 1
}
`)

	write("right.pill", `
import common as c

pub fn calc_right(x: i64) -> i64 {
    return c.mix(x) + c.BASE
}
`)

	write("mod_a.pill", `
import common

pub const LIMIT: i64 = 10

pub struct WrapCommon {
    pub inner: common.Triple,
    pub tail: i64,
}

fn helper(x: i64) -> i64 {
    return x + LIMIT
}

pub struct PubPt {
    pub x: i64,
    pub y: i64,
}

pub struct Item {
    pub tag: i64,
    hidden: i64,
}

impl Item {
    pub fn new(tag: i64, h: i64) -> Self {
        return Self { tag: tag, hidden: h }
    }

    fn priv_bonus(self) -> i64 {
        return self.hidden * 2
    }

    pub fn score(self) -> i64 {
        return self.tag + self.priv_bonus()
    }
}

pub enum Kind {
    Empty,
    Val(i64),
}

pub struct Box[T] {
    pub v: T,
}

impl[T] Box[T] {
    pub fn new(x: T) -> Self {
        return Self { v: x }
    }

    pub fn get(self) -> T {
        return self.v
    }
}

pub effect Ops {
    fn apply(a: i64, b: i64) -> i64
}

pub fn op_impl(a: i64, b: i64) -> i64 {
    return a + b
}

pub fn use_ops(x: i64) -> i64 / Ops {
    return Ops.apply(x, LIMIT)
}

pub fn compute(x: i64) -> i64 {
    let b = Box[i64].new(helper(x))
    let it = Item.new(3, 4)
    return b.get() + it.score()
}
`)

	write("mod_b.pill", `
pub const LIMIT: i64 = 20

fn helper(x: i64) -> i64 {
    return x * 2 + LIMIT
}

pub struct Item {
    pub tag: i64,
    hidden: i64,
}

impl Item {
    pub fn new(tag: i64, h: i64) -> Self {
        return Self { tag: tag, hidden: h }
    }

    fn priv_bonus(self) -> i64 {
        return self.hidden * 5
    }

    pub fn score(self) -> i64 {
        return self.tag * 10 + self.priv_bonus()
    }
}

pub enum Kind {
    Empty,
    Val(i64),
}

pub struct Box[T] {
    pub v: T,
}

impl[T] Box[T] {
    pub fn new(x: T) -> Self {
        return Self { v: x }
    }

    pub fn get(self) -> T {
        return self.v
    }
}

pub effect Ops {
    fn apply(a: i64, b: i64) -> i64
}

pub fn op_impl(a: i64, b: i64) -> i64 {
    return a * b
}

pub fn use_ops(x: i64) -> i64 / Ops {
    return Ops.apply(x, LIMIT)
}

pub fn compute(x: i64) -> i64 {
    let b = Box[i64].new(helper(x))
    let it = Item.new(3, 4)
    return b.get() + it.score()
}
`)

	write("mod_c.pill", `
pub const SCALE: i64 = 7

pub struct Pair {
    pub x: i64,
    pub y: i64,
}

pub fn add(a: i64, b: i64) -> i64 {
    return (a + b) * SCALE
}
`)

	write("mod_d.pill", `
pub const GLOB_K: i64 = 13

pub fn glob_fn(x: i64) -> i64 {
    return x + GLOB_K
}
`)

	mainPath := write("main.pill", `
import mod_a
import mod_b as mb
import mod_c { add, Pair, SCALE as SC }
import mod_d { * }
import left
import right
import common

struct FwdOuter {
    inner: FwdInner,
    tail: i64,
}

struct FwdInner {
    a: i64,
    b: i64,
    c: i64,
}

struct Pair2 {
    a: i64,
    b: i64,
}

@noinline
fn pick_slice(flag: i32, s: [u8]) -> [u8] {
    if flag <= 0 {
        return s
    }
    return "other"
}

@noinline
fn pick_pair(flag: i32, p: Pair2) -> Pair2 {
    if flag <= 0 {
        return p
    }
    return Pair2 { a: 0, b: 0 }
}

fn main() -> i32 {
    // Colliding constants
    if mod_a.LIMIT != 10 { return 1 }
    if mb.LIMIT != 20 { return 2 }

    // Colliding functions using private helpers, colliding Box[T], colliding Item
    // mod_a.compute(5) = (5+10) + (3 + 4*2) = 15 + 11 = 26
    // mb.compute(5)    = (5*2+20) + (3*10 + 4*5) = 30 + 50 = 80
    if mod_a.compute(5) != 26 { return 3 }
    if mb.compute(5) != 80 { return 4 }

    // Colliding types, constructors, methods, public field reads
    let ia = mod_a.Item.new(4, 3)
    let ib = mb.Item.new(4, 3)
    if ia.tag != 4 or ib.tag != 4 { return 5 }
    if ia.score() != 10 { return 6 }
    if ib.score() != 55 { return 7 }

    // Generic Box[i64].new across colliding modules
    let ba = mod_a.Box[i64].new(42)
    let bb = mb.Box[i64].new(99)
    if ba.get() != 42 or bb.get() != 99 { return 8 }

    // Cross-module struct literal & pattern match on all-pub struct
    let pt = mod_a.PubPt { x: 3, y: 4 }
    let psum = match pt {
        mod_a.PubPt { x, y } => x + y,
    }
    if psum != 7 { return 9 }

    // Colliding enums: tuple and unit variants + match
    let ka = mod_a.Kind.Val(11)
    let ke = mod_a.Kind.Empty
    let kb = mb.Kind.Val(22)
    let va = match ka {
        mod_a.Kind.Empty => 0,
        mod_a.Kind.Val(v) => v,
    }
    let ve = match ke {
        mod_a.Kind.Empty => 5,
        mod_a.Kind.Val(v) => v,
    }
    let vb = match kb {
        mb.Kind.Empty => 0,
        mb.Kind.Val(v) => v,
    }
    if va != 11 or ve != 5 or vb != 22 { return 10 }

    // Colliding algebraic effects & handlers with ply
    let ea = ply mod_a.Ops(mod_a.op_impl) { mod_a.use_ops(5) }
    let eb = ply mb.Ops(mb.op_impl) { mb.use_ops(5) }
    if ea != 15 { return 11 }
    if eb != 100 { return 12 }

    // Direct qualified effect op call inside ply
    let ea2 = ply mod_a.Ops(mod_a.op_impl) { mod_a.Ops.apply(6, 7) }
    if ea2 != 13 { return 13 }

    // Selective import with alias
    let pr = Pair { x: 2, y: 3 }
    if SC != 7 { return 14 }
    if add(pr.x, pr.y) != 35 { return 15 }

    // Glob import
    if GLOB_K != 13 { return 16 }
    if glob_fn(7) != 20 { return 17 }

    // Diamond import: left & right both import common
    // common.mix(4) = 4*3+100 = 112
    // left = 113, right = 212
    if left.calc_left(4) != 113 { return 18 }
    if right.calc_right(4) != 212 { return 19 }

    // Forward embedded struct and cross-module embedded struct (recursive layout)
    let fo = FwdOuter { inner: FwdInner { a: 1, b: 2, c: 3 }, tail: 4 }
    if fo.inner.a != 1 or fo.inner.b != 2 or fo.inner.c != 3 or fo.tail != 4 { return 20 }
    if @size_of(FwdOuter) != 32 { return 21 }
    let wc = mod_a.WrapCommon { inner: common.Triple { a: 10, b: 20, c: 30 }, tail: 40 }
    if wc.inner.a != 10 or wc.inner.b != 20 or wc.inner.c != 30 or wc.tail != 40 { return 22 }
    if @size_of(mod_a.WrapCommon) != 32 { return 23 }

    // Regression: early-exit shrink-wrapping must preserve 2-register (rdx) slice/struct returns
    let ps = pick_slice(0, "hello")
    if ps.len != 5 or ps[0] != b'h' or ps[4] != b'o' { return 24 }
    let pp = pick_pair(0, Pair2 { a: 11, b: 22 })
    if pp.a != 11 or pp.b != 22 { return 25 }

    return 0
}
`)

	runWinAndLinuxElf(t, pillc, root, mainPath, "namespaces")
}

func TestStage2NamespacesProjectRootFromTempDir(t *testing.T) {
	pillc := buildCompilerBinary(t)
	repoRoot := filepath.Dir(mustGetwd(t))
	base := t.TempDir()

	// Set up standalone compiler install layout: <base>/install/bin/pillc.exe + stdlib/core/*
	installBinDir := filepath.Join(base, "install", "bin")
	installStdCore := filepath.Join(base, "install", "stdlib", "core")
	if err := os.MkdirAll(installBinDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(installStdCore, 0755); err != nil {
		t.Fatal(err)
	}
	pillcBytes, err := os.ReadFile(pillc)
	if err != nil {
		t.Fatal(err)
	}
	standalonePillc := filepath.Join(installBinDir, "pillc.exe")
	if err := os.WriteFile(standalonePillc, pillcBytes, 0755); err != nil {
		t.Fatal(err)
	}
	for _, fn := range []string{"io.pill", "io_linux.pill", "math.pill"} {
		data, err := os.ReadFile(filepath.Join(repoRoot, "stdlib", "core", fn))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(installStdCore, fn), data, 0644); err != nil {
			t.Fatal(err)
		}
	}

	// Set up standalone user project outside repo root
	projDir := filepath.Join(base, "proj")
	if err := os.MkdirAll(filepath.Join(projDir, "src", "util"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "pill.toml"), []byte("name = \"demo\"\nversion = \"0.1.0\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "src", "util", "calc.pill"), []byte(`
import std.core.math as m

pub fn score(a: i64, b: i64) -> i64 {
    return m.clamp_i64(a + b, 0, 50)
}
`), 0644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(projDir, "src", "main.pill")
	if err := os.WriteFile(mainPath, []byte(`
import util.calc
import std.core.math as m

fn main() -> i32 {
    if calc.score(30, 40) != 50 { return 1 }
    if m.gcd_i64(24, 18) != 6 { return 2 }
    return 0
}
`), 0644); err != nil {
		t.Fatal(err)
	}

	// Invoke from os.TempDir() so CWD is neither repo root nor project root
	outBin := filepath.Join(base, "proj_out.exe")
	cmd := exec.Command(standalonePillc, "build", mainPath, "-o", outBin)
	cmd.Dir = os.TempDir()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("project-root build from temp dir failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(outBin).CombinedOutput(); err != nil {
		t.Fatalf("project-root run failed: %v\n%s", err, string(out))
	}
}

func TestStage2NamespacesErrorsAndCycles(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))

	writeCase := func(files map[string]string, entry string) string {
		dir := t.TempDir()
		for rel, content := range files {
			p := filepath.Join(dir, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(content), 0644); err != nil {
				t.Fatal(err)
			}
		}
		return filepath.Join(dir, entry)
	}

	modA := `
const PRIV_K: i64 = 9
fn hidden_fn() -> i64 { return PRIV_K }
struct PrivStruct { pub x: i64 }
enum PrivEnum { A, B }
effect PrivEff { fn ping() -> i64 }

pub struct Boxed {
    pub open: i64,
    closed: i64,
}

impl Boxed {
    pub fn new(o: i64, c: i64) -> Self {
        return Self { open: o, closed: c }
    }
    fn secret_method(self) -> i64 {
        return self.closed
    }
}

pub fn public_fn() -> i64 {
    return hidden_fn()
}
`

	cases := []struct {
		name  string
		files map[string]string
		entry string
		want  string
	}{
		{
			name: "unqualified_call_after_bare_import",
			files: map[string]string{
				"mod_a.pill": modA,
				"main.pill":  "import mod_a\nfn main() -> i32 { return i32(public_fn()) }\n",
			},
			entry: "main.pill",
			want:  "unknown function",
		},
		{
			name: "private_fn_qualified",
			files: map[string]string{
				"mod_a.pill": modA,
				"main.pill":  "import mod_a\nfn main() -> i32 { return i32(mod_a.hidden_fn()) }\n",
			},
			entry: "main.pill",
			want:  "private",
		},
		{
			name: "private_struct_qualified",
			files: map[string]string{
				"mod_a.pill": modA,
				"main.pill":  "import mod_a\nfn main() -> i32 { let s: mod_a.PrivStruct = mod_a.PrivStruct { x: 1 }; return i32(s.x) }\n",
			},
			entry: "main.pill",
			want:  "private",
		},
		{
			name: "private_enum_qualified",
			files: map[string]string{
				"mod_a.pill": modA,
				"main.pill":  "import mod_a\nfn main() -> i32 { let e = mod_a.PrivEnum.A; return 0 }\n",
			},
			entry: "main.pill",
			want:  "private",
		},
		{
			name: "private_const_qualified",
			files: map[string]string{
				"mod_a.pill": modA,
				"main.pill":  "import mod_a\nfn main() -> i32 { return i32(mod_a.PRIV_K) }\n",
			},
			entry: "main.pill",
			want:  "private",
		},
		{
			name: "private_effect_qualified",
			files: map[string]string{
				"mod_a.pill": modA,
				"main.pill":  "import mod_a\nfn hp() -> i64 { return 1 }\nfn main() -> i32 { let r = ply mod_a.PrivEff(hp) { mod_a.PrivEff.ping() }; return i32(r) }\n",
			},
			entry: "main.pill",
			want:  "private",
		},
		{
			name: "private_impl_method",
			files: map[string]string{
				"mod_a.pill": modA,
				"main.pill":  "import mod_a\nfn main() -> i32 { let b = mod_a.Boxed.new(1, 2); return i32(b.secret_method()) }\n",
			},
			entry: "main.pill",
			want:  "private",
		},
		{
			name: "default_private_field_read",
			files: map[string]string{
				"mod_a.pill": modA,
				"main.pill":  "import mod_a\nfn main() -> i32 { let b = mod_a.Boxed.new(1, 2); return i32(b.closed) }\n",
			},
			entry: "main.pill",
			want:  "private struct field",
		},
		{
			name: "default_private_field_write",
			files: map[string]string{
				"mod_a.pill": modA,
				"main.pill":  "import mod_a\nfn main() -> i32 { var b = mod_a.Boxed.new(1, 2); b.closed = 9; return 0 }\n",
			},
			entry: "main.pill",
			want:  "private struct field",
		},
		{
			name: "default_private_field_literal",
			files: map[string]string{
				"mod_a.pill": modA,
				"main.pill":  "import mod_a\nfn main() -> i32 { let b = mod_a.Boxed { open: 1, closed: 2 }; return i32(b.open) }\n",
			},
			entry: "main.pill",
			want:  "private struct field",
		},
		{
			name: "default_private_field_pattern",
			files: map[string]string{
				"mod_a.pill": modA,
				"main.pill":  "import mod_a\nfn main() -> i32 { let b = mod_a.Boxed.new(1, 2); return match b { mod_a.Boxed { open, closed } => i32(open + closed) } }\n",
			},
			entry: "main.pill",
			want:  "private struct field",
		},
		{
			name: "duplicate_module_alias",
			files: map[string]string{
				"a/util.pill": "pub fn f() -> i64 { return 1 }\n",
				"b/util.pill": "pub fn g() -> i64 { return 2 }\n",
				"main.pill":   "import a.util\nimport b.util\nfn main() -> i32 { return 0 }\n",
			},
			entry: "main.pill",
			want:  "alias",
		},
		{
			name: "ambiguous_glob_import",
			files: map[string]string{
				"a.pill":    "pub fn foo() -> i64 { return 1 }\n",
				"b.pill":    "pub fn foo() -> i64 { return 2 }\n",
				"main.pill": "import a { * }\nimport b { * }\nfn main() -> i32 { return i32(foo()) }\n",
			},
			entry: "main.pill",
			want:  "ambiguous",
		},
		{
			name: "nonexistent_selective_symbol",
			files: map[string]string{
				"mod_a.pill": modA,
				"main.pill":  "import mod_a { missing }\nfn main() -> i32 { return 0 }\n",
			},
			entry: "main.pill",
			want:  "not found",
		},
		{
			name: "private_selective_symbol",
			files: map[string]string{
				"mod_a.pill": modA,
				"main.pill":  "import mod_a { hidden_fn }\nfn main() -> i32 { return 0 }\n",
			},
			entry: "main.pill",
			want:  "private",
		},
		{
			name: "direct_cycle",
			files: map[string]string{
				"a.pill":    "import b\npub fn fa() -> i64 { return 1 }\n",
				"b.pill":    "import a\npub fn fb() -> i64 { return 2 }\n",
				"main.pill": "import a\nfn main() -> i32 { return i32(a.fa()) }\n",
			},
			entry: "main.pill",
			want:  "import cycle detected",
		},
		{
			name: "three_node_cycle",
			files: map[string]string{
				"a.pill":    "import b\npub fn fa() -> i64 { return 1 }\n",
				"b.pill":    "import c\npub fn fb() -> i64 { return 2 }\n",
				"c.pill":    "import a\npub fn fc() -> i64 { return 3 }\n",
				"main.pill": "import a\nfn main() -> i32 { return i32(a.fa()) }\n",
			},
			entry: "main.pill",
			want:  "import cycle detected",
		},
		{
			name: "self_cycle",
			files: map[string]string{
				"a.pill":    "import a\npub fn fa() -> i64 { return 1 }\n",
				"main.pill": "import a\nfn main() -> i32 { return i32(a.fa()) }\n",
			},
			entry: "main.pill",
			want:  "import cycle detected",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entry := writeCase(tc.files, tc.entry)
			runNsCheckFail(t, pillc, root, entry, tc.want)
		})
	}
}
