package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runMethodsCheckFail(t *testing.T, pillc, root, srcPath, wantSubstr string) {
	t.Helper()
	cmd := exec.Command(pillc, "check", srcPath)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected pillc check failure containing %q, but succeeded\nsource:\n%s\noutput:\n%s", wantSubstr, mustReadFile(t, srcPath), string(out))
	}
	if !strings.Contains(string(out), wantSubstr) {
		t.Fatalf("expected error containing %q, got:\n%s", wantSubstr, string(out))
	}
}

func mustReadFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(b)
}

func TestStage2MethodsWinLinuxAndAst(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
effect Ops {
    fn apply(a: i64, b: i64) -> i64
}

fn add_op(a: i64, b: i64) -> i64 { return a + b }

struct Point {
    x: i64,
    y: i64,
}

impl Point {
    fn new(x: i64, y: i64) -> Self {
        return Self { x: x, y: y }
    }

    fn origin() -> Self {
        return Self.new(0, 0)
    }

    fn sq_len(self) -> i64 {
        return self.x * self.x + self.y * self.y
    }

    fn shifted(self: let Point, dx: i64, dy: i64) -> Self {
        return Self { x: self.x + dx, y: self.y + dy }
    }

    fn move_by(inout self, dx: i64, dy: i64) {
        self.x += dx
        self.y += dy
    }

    fn add_mut(self: inout Self, other: let Self) {
        self.x += other.x
        self.y += other.y
    }

    fn sum_into(self: sink Point) -> i64 {
        return self.x + self.y
    }

    fn tag[U](self, val: U) -> U {
        return val
    }

    pea fn pure_sum(self) -> i64 {
        return self.x + self.y
    }

    fn eff_combine(self, extra: i64) -> i64 / Ops {
        return Ops.apply(self.x + self.y, extra)
    }
}

// Second impl block for same type
impl Point {
    fn manhattan(self) -> i64 {
        var ax = self.x
        if ax < 0 { ax = -ax }
        var ay = self.y
        if ay < 0 { ay = -ay }
        return ax + ay
    }

    fn countdown(self, n: i64) -> i64 {
        if n <= 0 { return 0 }
        return n + self.countdown(n - 1)
    }
}

enum State {
    Idle,
    Running(i64),
    Done(i64),
}

impl State {
    fn start(v: i64) -> Self {
        return Self.Running(v)
    }

    fn idle() -> Self {
        return Self.Idle
    }

    fn code(self) -> i64 {
        return match self {
            Self.Idle => 0,
            Self.Running(n) => n,
            Self.Done(n) => n + 100,
        }
    }

    fn is_done(self) -> bool {
        return match self {
            Done(_) => true,
            _ => false,
        }
    }
}

struct Box[T] {
    val: T,
}

impl[T] Box[T] {
    fn new(v: T) -> Self {
        return Self { val: v }
    }

    fn get(self) -> T {
        return self.val
    }

    fn describe_tag(self) -> i64 {
        return 10
    }

    fn replace(inout self, v: T) {
        self.val = v
    }

    fn pick[U](self, u: U) -> U {
        return u
    }
}

// Specialized concrete impl overrides generic describe_tag and adds extra method
impl Box[i64] {
    fn describe_tag(self) -> i64 {
        return 20
    }

    fn doubled(self) -> i64 {
        return self.val * 2
    }
}

struct Pair[A, B] {
    first: A,
    second: B,
}

impl[A, B] Pair[A, B] {
    fn make(a: A, b: B) -> Self {
        return Self { first: a, second: b }
    }

    fn get_first(self) -> A {
        return self.first
    }

    fn get_second(self) -> B {
        return self.second
    }

    fn swapped(self) -> Pair[B, A] {
        return Pair[B, A] { first: self.second, second: self.first }
    }
}

enum Maybe[T] {
    Just(T),
    Nothing,
}

impl[T] Maybe[T] {
    fn unwrap_or(self, fallback: T) -> T {
        return match self {
            Self.Just(v) => v,
            Self.Nothing => fallback,
        }
    }
}

struct OwnedCounter {
    priv ptr: *mut i64,
    priv drops_out: *mut i64,
}

impl OwnedCounter {
    fn new(v: i64, drops_out: *mut i64) -> Self {
        unsafe { return Self { ptr: 0 as *mut i64, drops_out: drops_out } }
    }

    fn mark_init(inout self, p: *mut i64) {
        self.ptr = p
    }

    fn get_val(self) -> i64 {
        unsafe { return *self.ptr }
    }

    @drop
    fn drop(sink self) {
        unsafe {
            if (self.drops_out as usize) != 0 {
                *self.drops_out = *self.drops_out + 1
            }
        }
    }
}

struct GenericDrop[T] {
    priv val: T,
    priv drops_out: *mut i64,
}

impl[T] GenericDrop[T] {
    fn new(v: T, drops_out: *mut i64) -> Self {
        return Self { val: v, drops_out: drops_out }
    }

    fn value(self) -> T {
        return self.val
    }

    @drop
    fn drop(sink self) {
        unsafe {
            if (self.drops_out as usize) != 0 {
                *self.drops_out = *self.drops_out + 10
            }
        }
    }
}

struct Holder {
    priv p: Point,
}

impl Holder {
    fn new(x: i64, y: i64) -> Self {
        return Self { p: Point.new(x, y) }
    }

    fn read_x(self) -> i64 {
        return self.p.x
    }

    fn bump(inout self, dx: i64) {
        self.p.move_by(dx, 0)
    }
}

fn check_drops() -> i64 {
    var drops: i64 = 0
    var x: i64 = 77
    {
        var oc = OwnedCounter.new(0, &drops)
        unsafe { oc.mark_init(&x) }
        if oc.get_val() != 77 { return -1 }
    }
    {
        let gd = GenericDrop[i64].new(123, &drops)
        if gd.value() != 123 { return -2 }
    }
    {
        let gd2 = GenericDrop[Point].new(Point.new(1, 2), &drops)
        if gd2.value().sq_len() != 5 { return -3 }
    }
    return drops
}

fn main() -> i32 {
    var p = Point.new(3, 4)
    if p.sq_len() != 25 { return 1 }
    let o = Point.origin()
    if o.sq_len() != 0 { return 2 }

    // Chained calls on temporaries + inout mutation on var
    let ch = Point.new(1, 2).shifted(2, 2).sq_len()
    if ch != 25 { return 3 }
    p.move_by(-1, -7)
    if p.manhattan() != 5 { return 4 }

    // Explicit UFCS associated call
    if Point.sq_len(p) != 13 { return 5 }

    // Recursive method
    if p.countdown(5) != 15 { return 6 }

    // sink method on Copy struct (moves pm; p remains live)
    let pm = Point.new(2, -3)
    let sv = pm.sum_into()
    if sv != -1 { return 7 }

    // pea method and effect inside method
    if p.pure_sum() != -1 { return 8 }
    let eff = ply Ops(add_op) { p.eff_combine(10) }
    if eff != 9 { return 9 }

    // add_mut with disjoint value
    let q = Point.new(2, 3)
    p.add_mut(q)
    if p.x != 4 or p.y != 0 { return 10 }

    // Generic method on concrete impl
    if p.tag[i64](123) != 123 { return 11 }

    // Array indexing followed by method call (must not be confused with generic assoc call)
    let pts: [Point; 2] = [Point.new(3, 4), Point.new(6, 8)]
    if pts[0].sq_len() != 25 or pts[1].sq_len() != 100 { return 12 }

    // Enum methods & Self.Variant / Self.Unit
    let s0 = State.idle()
    let s1 = State.start(42)
    let s2 = State.Done(5)
    if s0.code() != 0 or s1.code() != 42 or s2.code() != 105 { return 13 }
    if s1.is_done() or not s2.is_done() { return 14 }

    // Generic impl + specialized concrete impl
    var bi = Box[i64].new(21)
    if bi.get() != 21 or bi.doubled() != 42 or bi.describe_tag() != 20 { return 15 }
    bi.replace(30)
    if bi.get() != 30 or bi.pick[bool](true) != true { return 16 }

    let bp = Box[Point].new(Point.new(3, 4))
    if bp.get().sq_len() != 25 or bp.describe_tag() != 10 { return 17 }

    let nested = Box[Option[i64]].new(Some(7))
    let nv = match nested.get() {
        Some(v) => v,
        None => 0,
    }
    if nv != 7 or nested.describe_tag() != 10 { return 18 }

    // Multi-parameter generic impl
    let pair = Pair[Point, i64].make(Point.new(5, 12), 9)
    if pair.get_first().sq_len() != 169 or pair.get_second() != 9 { return 19 }
    let sw = pair.swapped()
    if sw.get_first() != 9 or sw.get_second().x != 5 { return 20 }

    // Generic enum impl
    let mj = Maybe[i64].Just(88)
    let mn = Maybe[i64].Nothing
    if mj.unwrap_or(1) != 88 or mn.unwrap_or(1) != 1 { return 21 }

    // Private field access from impl in same module + nested field method call
    var h = Holder.new(10, 20)
    h.bump(5)
    if h.read_x() != 15 { return 22 }

    // Raw pointer auto-deref inside unsafe
    var p2 = Point.new(6, 8)
    unsafe {
        let pp: *mut Point = &p2
        if pp.sq_len() != 100 { return 23 }
        pp.move_by(1, 0)
        if pp.x != 7 { return 24 }
    }

    // Concrete @drop + generic @drop inside impl
    let d = check_drops()
    if d != 21 { return 25 }

    return 0
}
`
	srcPath := filepath.Join(dir, "methods.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Windows MIR
	winBin := filepath.Join(dir, "methods_win.exe")
	cmd := exec.Command(pillc, "build", srcPath, "-o", winBin)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("windows MIR build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winBin).CombinedOutput(); err != nil {
		t.Fatalf("windows MIR run failed: %v\n%s", err, string(out))
	}

	// 2. Windows --ast parity (automatic RAII @drop emission is MIR-only, matching Stage 1)
	astSrc := strings.Replace(src, "if d != 21 { return 25 }", "if d != 0 { return 25 }", 1)
	astSrcPath := filepath.Join(dir, "methods_ast.pill")
	if err := os.WriteFile(astSrcPath, []byte(astSrc), 0644); err != nil {
		t.Fatal(err)
	}
	astBin := filepath.Join(dir, "methods_ast.exe")
	code, _, stderr := runAstWin(t, pillc, root, astSrcPath, astBin)
	if code != 0 {
		t.Fatalf("windows --ast run exited %d (stderr: %s)", code, stderr)
	}

	// 3. Linux ELF64 via WSL
	if _, err := exec.LookPath("wsl"); err != nil {
		t.Log("WSL unavailable; skipping Linux methods check")
		return
	}
	elfPath := filepath.Join(dir, "methods.elf")
	lcmd := exec.Command(pillc, "build", "--target=linux", srcPath, "-o", elfPath)
	lcmd.Dir = root
	if out, err := lcmd.CombinedOutput(); err != nil {
		t.Fatalf("linux build failed: %v\n%s", err, string(out))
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
		t.Fatalf("linux run failed: %v\n%s", err, string(rout))
	}
	if !strings.Contains(string(rout), "EXIT=0") {
		t.Fatalf("linux methods binary expected EXIT=0, got:\n%s", string(rout))
	}
}

func TestStage2MethodsNegativeAndSafety(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	// Helper module for cross-module private field test
	modPath := filepath.Join(dir, "secret.pill")
	modSrc := `
pub struct Secret {
    priv code: i64,
}
impl Secret {
    pub fn make(c: i64) -> Self { return Self { code: c } }
    pub fn read(self) -> i64 { return self.code }
}
`
	if err := os.WriteFile(modPath, []byte(modSrc), 0644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "inout_on_immutable_let",
			src: `
struct C { n: i64 }
impl C { fn inc(inout self) { self.n += 1 } }
fn main() -> i32 { let c = C { n: 0 }; c.inc(); return 0 }
`,
			want: "immutable binding",
		},
		{
			name: "inout_overlapping_arg_self",
			src: `
struct C { n: i64 }
impl C { fn add_other(inout self, o: let C) { self.n += o.n } }
fn main() -> i32 { var c = C { n: 1 }; c.add_other(c); return 0 }
`,
			want: "conflicting access to overlapping path",
		},
		{
			name: "inout_overlapping_field_arg",
			src: `
struct C { n: i64 }
impl C { fn add_val(inout self, v: i64) { self.n += v } }
fn main() -> i32 { var c = C { n: 1 }; c.add_val(c.n); return 0 }
`,
			want: "conflicting access to overlapping path",
		},
		{
			name: "inout_on_rvalue_temp",
			src: `
struct C { n: i64 }
impl C {
    fn new(v: i64) -> Self { return Self { n: v } }
    fn inc(inout self) { self.n += 1 }
}
fn main() -> i32 { C.new(1).inc(); return 0 }
`,
			want: "non-addressable",
		},
		{
			name: "sink_use_after_move",
			src: `
struct S { v: i64 }
impl S { fn consume(sink self) -> i64 { return self.v } }
fn main() -> i32 {
    let s = S { v: 1 }
    let a = s.consume()
    let b = s.consume()
    return i32(a + b)
}
`,
			want: "use of moved value",
		},
		{
			name: "sink_owned_from_borrowed_param",
			src: `
struct Owned { priv p: *mut u8 }
impl Owned {
    fn take(sink self) {}
}
fn bad(o: let Owned) {
    o.take()
}
fn main() -> i32 { return 0 }
`,
			want: "borrowed parameter",
		},
		{
			name: "view_invalidated_by_inout_method",
			src: `
struct Buf { priv p: *mut i64, priv len: usize }
impl Buf {
    fn as_slice(self) -> [i64] { unsafe { return make_slice(self.p, self.len) } }
    fn push(inout self, v: i64) { self.len += 1 }
}
fn main() -> i32 {
    var b = unsafe { Buf { p: 0 as *mut i64, len: 0 } }
    let s = b.as_slice()
    b.push(1)
    return i32(s[0])
}
`,
			want: "cannot use view",
		},
		{
			name: "view_escape_from_local_method",
			src: `
struct Buf { priv p: *mut i64, priv len: usize }
impl Buf {
    fn as_slice(self) -> [i64] { unsafe { return make_slice(self.p, self.len) } }
}
fn bad() -> [i64] {
    let b = unsafe { Buf { p: 0 as *mut i64, len: 0 } }
    return b.as_slice()
}
fn main() -> i32 { return 0 }
`,
			want: "cannot return view",
		},
		{
			name: "duplicate_method",
			src: `
struct P { x: i64 }
impl P { fn f(self) -> i64 { return self.x } }
impl P { fn f(self) -> i64 { return 0 } }
fn main() -> i32 { return 0 }
`,
			want: "duplicate method",
		},
		{
			name: "wrong_self_type",
			src: `
struct P { x: i64 }
impl P { fn bad(self: i64) -> i64 { return self } }
fn main() -> i32 { return 0 }
`,
			want: "impl target type",
		},
		{
			name: "assoc_fn_called_on_instance",
			src: `
struct P { x: i64 }
impl P { fn make(x: i64) -> Self { return Self { x: x } } }
fn main() -> i32 { let p = P { x: 1 }; let q = p.make(2); return i32(q.x) }
`,
			want: "cannot call associated function on a value",
		},
		{
			name: "autoderef_outside_unsafe",
			src: `
struct P { x: i64 }
impl P { fn get(self) -> i64 { return self.x } }
fn main() -> i32 {
    var p = P { x: 3 }
    let pp: *mut P = &p
    return i32(pp.get())
}
`,
			want: "unsafe",
		},
		{
			name: "autoderef_inout_on_const_ptr",
			src: `
struct P { x: i64 }
impl P { fn inc(inout self) { self.x += 1 } }
fn f(pp: *P) {
    unsafe { pp.inc() }
}
fn main() -> i32 { return 0 }
`,
			want: "immutable raw pointer",
		},
		{
			name: "autoderef_sink_rejected",
			src: `
struct P { x: i64 }
impl P { fn take(sink self) {} }
fn f(pp: *mut P) {
    unsafe { pp.take() }
}
fn main() -> i32 { return 0 }
`,
			want: "cannot call sink method",
		},
		{
			name: "priv_field_from_other_module_impl",
			src: `
import secret { * }
impl Secret {
    fn steal(self) -> i64 { return self.code }
}
fn main() -> i32 { let s = Secret.make(5); return i32(s.steal()) }
`,
			want: "private struct field",
		},
		{
			name: "pea_method_calling_alloc",
			src: `
extern "kernel32.dll" fn HeapAlloc(h: *mut u8, flags: u32, sz: usize) -> *mut u8
struct A { x: i64 }
impl A {
    fn alloc_it(self) -> *mut u8 { unsafe { return HeapAlloc(0 as *mut u8, 0, 8) } }
    pea fn bad(self) -> *mut u8 { return self.alloc_it() }
}
fn main() -> i32 { return 0 }
`,
			want: "no_alloc",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(dir, tc.name+".pill")
			if err := os.WriteFile(p, []byte(tc.src), 0644); err != nil {
				t.Fatal(err)
			}
			runMethodsCheckFail(t, pillc, root, p, tc.want)
		})
	}
}

func TestStage2MethodsLSP(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "lsp_methods.pill")
	src := "struct Counter {\n    n: i64,\n}\nimpl Counter {\n    fn bump(inout self, d: i64) {\n        self.n += d\n    }\n}\nfn main() -> i32 {\n    var c = Counter { n: 0 }\n    c.bump(1)\n    return 0\n}\n"
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	uri := "file:///" + strings.ReplaceAll(srcPath, "\\", "/")

	send := func(w *bytes.Buffer, obj any) {
		b, err := json.Marshal(obj)
		if err != nil {
			t.Fatal(err)
		}
		w.WriteString("Content-Length: ")
		w.WriteString(itoa(len(b)))
		w.WriteString("\r\n\r\n")
		w.Write(b)
	}

	var inBuf bytes.Buffer
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{}})
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "pill", "version": 1, "text": src}}})
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "textDocument/documentSymbol", "params": map[string]any{"textDocument": map[string]any{"uri": uri}}})
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "id": 3, "method": "textDocument/definition", "params": map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 10, "character": 7}}})
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "id": 4, "method": "textDocument/hover", "params": map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 10, "character": 7}}})
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "id": 5, "method": "textDocument/completion", "params": map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 10, "character": 7}}})
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "id": 6, "method": "shutdown"})
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "method": "exit"})

	cmd := exec.Command(pillc, "lsp")
	cmd.Dir = root
	cmd.Stdin = &inBuf
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pillc lsp failed: %v\n%s", err, string(out))
	}
	s := string(out)
	if !strings.Contains(s, `"name":"bump","kind":6`) {
		t.Fatalf("expected documentSymbol method bump with kind 6, got:\n%s", s)
	}
	if !strings.Contains(s, `"id":3,"result":{"uri":`) || !strings.Contains(s, `"line":4`) {
		t.Fatalf("expected definition for bump at line 4, got:\n%s", s)
	}
	if !strings.Contains(s, `"id":4,"result":{"contents":`) || !strings.Contains(s, `fn bump(inout self, d: i64)`) {
		t.Fatalf("expected hover for bump signature, got:\n%s", s)
	}
	if !strings.Contains(s, `"label":"bump","kind":2`) {
		t.Fatalf("expected completion item bump with kind 2, got:\n%s", s)
	}
}
