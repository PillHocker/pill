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

func TestStage2TraitsAndInferenceWinLinuxAndAst(t *testing.T) {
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

	write("mod_tr.pill", `
import std.core.fmt { * }

pub trait Scorer {
    fn score(self) -> i64
    fn bonus(self) -> i64 {
        return self.score() + 10
    }
}

@derive(Eq, Ord, Hash, Show, Clone)
pub struct SecretBox {
    pub tag: i64,
    secret: i64,
}

impl SecretBox {
    pub fn new(t: i64, s: i64) -> Self {
        return Self { tag: t, secret: s }
    }
}

impl Scorer for SecretBox {
    fn score(self) -> i64 {
        return self.tag + self.secret
    }
}

pub fn max2[T: Ord](a: T, b: T) -> T {
    if a.cmp(b) >= 0 {
        return a
    }
    return b
}
`)

	src := `
import std.core.fmt { * }
import mod_tr

trait BaseVal {
    fn val(self) -> i64
    fn doubled(self) -> i64 {
        return self.val() * 2
    }
    fn tripled(self) -> i64 {
        return self.val() * 3
    }
}

trait Named: Eq {
    fn tag(self) -> i64
}

trait AltTag {
    fn tag(self) -> i64
}

@derive(Eq, Ord, Hash, Show, Clone)
struct Point {
    pub x: i64,
    pub y: i64,
}

@derive(Eq, Ord, Hash, Show, Clone)
struct Nested {
    pub p: Point,
    pub arr: [i64; 3],
}

@derive(Eq, Ord, Hash, Show, Clone)
enum Kind {
    Empty,
    Num(i64),
    Pair(i64, i64),
}

@derive(Eq, Clone)
struct GenPair[T, U] {
    pub a: T,
    pub b: U,
}

impl BaseVal for Point {
    fn val(self) -> i64 {
        return self.x + self.y
    }
    fn tripled(self) -> i64 {
        return self.val() * 3 + 1
    }
}

impl Named for Point {
    fn tag(self) -> i64 {
        return self.x * 10 + self.y
    }
}

impl AltTag for Point {
    fn tag(self) -> i64 {
        return self.y * 10 + self.x
    }
}

struct Box[T] {
    pub v: T,
}

impl[T] Box[T] {
    pub fn new(x: T) -> Self {
        return Self { v: x }
    }
    pub fn pick[U](self, other: U) -> U {
        return other
    }
}

impl[T: Eq] BaseVal for Box[T] {
    fn val(self) -> i64 {
        if self.v.eq(self.v) {
            return 7
        }
        return 0
    }
}

struct DropTrack {
    pub ptr: *mut i64,
}

impl Drop for DropTrack {
    fn drop(sink self) {
        unsafe {
            *self.ptr = *self.ptr + 1
        }
    }
}

fn check_drop() -> i64 {
    var count: i64 = 0
    {
        let _d = DropTrack { ptr: &count }
    }
    return count
}

fn id[T](x: T) -> T {
    return x
}

fn pick_max[T: Ord](a: T, b: T) -> T {
    if a.cmp(b) >= 0 {
        return a
    }
    return b
}

fn eq_any[T: Eq](a: T, b: T) -> bool {
    return a.eq(b)
}

fn slice_first[T](xs: [T]) -> T {
    return xs[0]
}

fn unbox[T](b: Box[T]) -> T {
    return b.v
}

fn make_zero[T](hint: T) -> T {
    return hint
}

fn show_into[T: Show](x: T, out: inout FmtBuf) {
    x.show(inout out)
}

fn main() -> i32 {
    // 1. User traits, defaults, overrides, supertrait, UFCS disambiguation
    let p1 = Point { x: 2, y: 5 }
    let p2 = p1.clone()
    let p3 = Point { x: 3, y: 1 }
    if p1.val() != 7 or p1.doubled() != 14 or p1.tripled() != 22 { return 1 }
    if Named.tag(p1) != 25 or AltTag.tag(p1) != 52 { return 2 }

    // 2. Derived Eq, Ord, Hash, Clone on struct, nested + array, enum, generic struct
    if not p1.eq(p2) or p1.eq(p3) { return 3 }
    if p1.cmp(p3) >= 0 or p3.cmp(p1) <= 0 or p1.cmp(p2) != 0 { return 4 }
    if p1.hash() != p2.hash() { return 5 }

    let n1 = Nested { p: p1, arr: [1, 2, 3] }
    let n2 = n1.clone()
    let n3 = Nested { p: p1, arr: [1, 2, 4] }
    if not n1.eq(n2) or n1.eq(n3) or n1.cmp(n3) >= 0 { return 6 }
    if n1.hash() != n2.hash() { return 7 }

    let k0 = Kind.Empty
    let k1 = Kind.Num(9)
    let k2 = Kind.Pair(1, 2)
    let k2c = k2.clone()
    if not k2.eq(k2c) or k0.eq(k1) or k1.cmp(k2) >= 0 { return 8 }
    if k2.hash() != k2c.hash() { return 9 }

    let gp1 = GenPair[i64, bool] { a: 4, b: true }
    let gp2 = gp1.clone()
    if not gp1.eq(gp2) { return 10 }

    // 3. Cross-module pub trait + @derive with private field + UFCS
    let sb1 = mod_tr.SecretBox.new(3, 8)
    let sb2 = sb1.clone()
    let sb3 = mod_tr.SecretBox.new(3, 9)
    if not sb1.eq(sb2) or sb1.eq(sb3) or sb1.cmp(sb3) >= 0 { return 11 }
    if mod_tr.Scorer.score(sb1) != 11 or sb1.bonus() != 21 { return 12 }

    // 4. Generic trait impl
    let bp = Box[Point].new(p1)
    if bp.val() != 7 or bp.doubled() != 14 { return 13 }

    // 5. Built-in primitive trait impls
    let ai: i32 = 4
    let bi: i32 = 9
    if not ai.eq(4) or ai.cmp(bi) >= 0 or (42 as u64).hash() == 0 { return 14 }
    if not true.clone() { return 15 }

    // 6. Generic call type inference
    if pick_max(3, 7) != 7 { return 16 }
    if pick_max(ai, 5) != 5 { return 17 }
    if pick_max(5, ai) != 5 { return 18 }
    let ip = id(p1)
    if not eq_any(ip, p2) { return 19 }
    let arr: [i64; 3] = [11, 22, 33]
    if slice_first(arr[0..3]) != 11 { return 20 }
    if unbox(Box[i64].new(9)) != 9 { return 21 }
    if mod_tr.max2(12, 5) != 12 { return 22 }
    if bp.pick(99) != 99 { return 23 }
    let ret_inf: i32 = make_zero(17)
    if ret_inf != 17 { return 24 }

    // 7. Show formatting into buffer
    var buf: [u8; 128] = [0; 128]
    unsafe {
        var fb = fmt_from_raw(&buf[0], 128)
        show_into(p1, inout fb)
        fmt_byte(inout fb, b'|')
        show_into(k1, inout fb)
        fmt_byte(inout fb, b'|')
        show_into(42, inout fb)
        let s = fmt_slice(fb)
        if s.len == 0 { return 25 }
    }

    // 8. Drop trait RAII (MIR only)
    let drops = check_drop()
    if drops != 1 { return 26 }

    return 0
}
`
	srcPath := write("main.pill", src)

	// 1. Windows MIR
	winBin := filepath.Join(dir, "traits_win.exe")
	cmd := exec.Command(pillc, "build", srcPath, "-o", winBin)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("windows MIR build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winBin).CombinedOutput(); err != nil {
		t.Fatalf("windows MIR run failed: %v\n%s", err, string(out))
	}

	// 2. Windows --ast parity (RAII Drop is MIR-only)
	astSrc := strings.Replace(src, "if drops != 1 { return 26 }", "if drops != 0 { return 26 }", 1)
	astPath := write("main_ast.pill", astSrc)
	astBin := filepath.Join(dir, "traits_ast.exe")
	code, _, stderr := runAstWin(t, pillc, root, astPath, astBin)
	if code != 0 {
		t.Fatalf("windows --ast run exited %d (stderr: %s)", code, stderr)
	}

	// 3. Linux ELF64 via WSL
	if _, err := exec.LookPath("wsl"); err != nil {
		t.Log("WSL unavailable; skipping Linux traits check")
		return
	}
	elfPath := filepath.Join(dir, "traits.elf")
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
		t.Fatalf("linux ELF64 binary expected EXIT=0, got:\n%s", string(rout))
	}
}

func TestStage2TraitsAndInferenceNegative(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	writeCase := func(files map[string]string, entry string) string {
		sub := filepath.Join(dir, t.Name())
		for name, content := range files {
			p := filepath.Join(sub, name)
			if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(content), 0644); err != nil {
				t.Fatal(err)
			}
		}
		return filepath.Join(sub, entry)
	}

	cases := []struct {
		name  string
		files map[string]string
		entry string
		want  string
	}{
		{
			name: "unsatisfied_bound_at_call",
			files: map[string]string{
				"main.pill": `
struct Plain { x: i64 }
fn need_eq[T: Eq](a: T, b: T) -> bool { return a.eq(b) }
fn main() -> i32 {
    let p = Plain { x: 1 }
    if need_eq(p, p) { return 1 }
    return 0
}
`,
			},
			entry: "main.pill",
			want:  "does not satisfy trait bound",
		},
		{
			name: "missing_required_method",
			files: map[string]string{
				"main.pill": `
trait Foo { fn bar(self) -> i64 }
struct S { x: i64 }
impl Foo for S {}
fn main() -> i32 { return 0 }
`,
			},
			entry: "main.pill",
			want:  "missing required trait method",
		},
		{
			name: "unknown_trait_method",
			files: map[string]string{
				"main.pill": `
trait Foo { fn bar(self) -> i64 }
struct S { x: i64 }
impl Foo for S {
    fn bar(self) -> i64 { return self.x }
    fn extra(self) -> i64 { return 0 }
}
fn main() -> i32 { return 0 }
`,
			},
			entry: "main.pill",
			want:  "not a member of trait",
		},
		{
			name: "signature_mismatch",
			files: map[string]string{
				"main.pill": `
trait Foo { fn bar(self) -> i64 }
struct S { x: i64 }
impl Foo for S {
    fn bar(self) -> i32 { return 0 }
}
fn main() -> i32 { return 0 }
`,
			},
			entry: "main.pill",
			want:  "does not match trait definition",
		},
		{
			name: "duplicate_impl",
			files: map[string]string{
				"main.pill": `
trait Foo { fn bar(self) -> i64 }
struct S { x: i64 }
impl Foo for S { fn bar(self) -> i64 { return 1 } }
impl Foo for S { fn bar(self) -> i64 { return 2 } }
fn main() -> i32 { return 0 }
`,
			},
			entry: "main.pill",
			want:  "duplicate trait impl",
		},
		{
			name: "private_trait_cross_module",
			files: map[string]string{
				"m.pill":    "trait Hidden { fn go(self) -> i64 }\n",
				"main.pill": "import m\nstruct S { x: i64 }\nimpl m.Hidden for S { fn go(self) -> i64 { return 1 } }\nfn main() -> i32 { return 0 }\n",
			},
			entry: "main.pill",
			want:  "private",
		},
		{
			name: "missing_supertrait",
			files: map[string]string{
				"main.pill": `
trait Sub: Eq { fn id(self) -> i64 }
struct S { x: i64 }
impl Sub for S { fn id(self) -> i64 { return self.x } }
fn main() -> i32 { return 0 }
`,
			},
			entry: "main.pill",
			want:  "supertrait",
		},
		{
			name: "derive_eq_non_eq_field",
			files: map[string]string{
				"main.pill": `
struct NoEq { x: i64 }
@derive(Eq)
struct Wrap { pub inner: NoEq }
fn main() -> i32 { return 0 }
`,
			},
			entry: "main.pill",
			want:  "derive",
		},
		{
			name: "ambiguous_trait_method",
			files: map[string]string{
				"main.pill": `
trait A { fn tag(self) -> i64 }
trait B { fn tag(self) -> i64 }
struct S { x: i64 }
impl A for S { fn tag(self) -> i64 { return 1 } }
impl B for S { fn tag(self) -> i64 { return 2 } }
fn main() -> i32 {
    let s = S { x: 0 }
    return i32(s.tag())
}
`,
			},
			entry: "main.pill",
			want:  "ambiguous",
		},
		{
			name: "conflicting_inferred_type_args",
			files: map[string]string{
				"main.pill": `
fn same[T](a: T, b: T) -> T { return a }
fn main() -> i32 {
    let _x = same(1 as i64, true)
    return 0
}
`,
			},
			entry: "main.pill",
			want:  "cannot infer",
		},
		{
			name: "uninferrable_type_param",
			files: map[string]string{
				"main.pill": `
fn zero_of[T]() -> i64 { return 0 }
fn main() -> i32 {
    let _x = zero_of()
    return 0
}
`,
			},
			entry: "main.pill",
			want:  "cannot infer",
		},
		{
			name: "show_without_fmtbuf",
			files: map[string]string{
				"main.pill": `
@derive(Show)
struct S { pub x: i64 }
fn main() -> i32 { return 0 }
`,
			},
			entry: "main.pill",
			want:  "FmtBuf",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entry := writeCase(tc.files, tc.entry)
			runNsCheckFail(t, pillc, root, entry, tc.want)
		})
	}
}

func TestStage2TraitsLSP(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "lsp_traits.pill")
	src := "trait Greeter {\n    fn greet(self) -> i64\n}\nstruct Bot {\n    n: i64,\n}\nimpl Greeter for Bot {\n    fn greet(self) -> i64 {\n        return self.n\n    }\n}\nfn main() -> i32 {\n    \n    return 0\n}\n"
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
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "id": 3, "method": "textDocument/definition", "params": map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 6, "character": 6}}})
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "id": 4, "method": "textDocument/hover", "params": map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 6, "character": 6}}})
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "id": 5, "method": "textDocument/completion", "params": map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 12, "character": 4}}})
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "id": 6, "method": "textDocument/completion", "params": map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 0, "character": 2}}})
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "id": 7, "method": "shutdown"})
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "method": "exit"})

	cmd := exec.Command(pillc, "lsp")
	cmd.Dir = root
	cmd.Stdin = &inBuf
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pillc lsp failed: %v\n%s", err, string(out))
	}
	s := string(out)
	if !strings.Contains(s, `"name":"Greeter","kind":11`) {
		t.Fatalf("expected documentSymbol trait Greeter with kind 11, got:\n%s", s)
	}
	if !strings.Contains(s, `"name":"greet","kind":6`) {
		t.Fatalf("expected documentSymbol trait method greet with kind 6, got:\n%s", s)
	}
	if !strings.Contains(s, `"id":3,"result":{"uri":`) || !strings.Contains(s, `"line":0`) {
		t.Fatalf("expected definition for Greeter at line 0, got:\n%s", s)
	}
	if !strings.Contains(s, `"id":4,"result":{"contents":`) || !strings.Contains(s, `trait Greeter`) {
		t.Fatalf("expected hover for Greeter signature, got:\n%s", s)
	}
	if !strings.Contains(s, `"label":"Greeter","kind":8`) {
		t.Fatalf("expected completion item Greeter with kind 8, got:\n%s", s)
	}
	if !strings.Contains(s, `"label":"greet","kind":2`) {
		t.Fatalf("expected completion item greet with kind 2, got:\n%s", s)
	}
	if !strings.Contains(s, `"label":"trait","kind":14`) {
		t.Fatalf("expected completion item trait with kind 14, got:\n%s", s)
	}
	if !strings.Contains(s, `"label":"@derive","kind":14`) {
		t.Fatalf("expected completion item @derive with kind 14, got:\n%s", s)
	}
}
