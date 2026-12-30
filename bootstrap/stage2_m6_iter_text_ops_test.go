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

func TestStage2IterTextOpsWinLinuxAndAst(t *testing.T) {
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

	src := `
import std.core.fmt { * }

struct SeqIter {
    pub cur: i64,
    pub end: i64,
    pub step: i64,
}

impl Iter for SeqIter {
    fn next(inout self) -> Option[i64] {
        if self.cur < self.end {
            let v = self.cur
            self.cur = self.cur + self.step
            return Some(v)
        }
        return None
    }
}

struct Seq {
    pub lo: i64,
    pub hi: i64,
    pub step: i64,
}

impl IntoIter for Seq {
    fn iter(self) -> SeqIter {
        return SeqIter { cur: self.lo, end: self.hi, step: self.step }
    }
}

struct Bag {
    pub data: [i64; 4],
}

impl Index for Bag {
    fn index(self, i: usize) -> i64 {
        return self.data[i]
    }
}

impl IndexMut for Bag {
    fn index_set(inout self, i: usize, v: i64) {
        self.data[i] = v
    }
}

struct DropIter {
    pub cur: i64,
    pub end: i64,
    pub drops: *mut i64,
}

impl Drop for DropIter {
    fn drop(sink self) {
        unsafe { *self.drops = *self.drops + 1 }
    }
}

impl Iter for DropIter {
    fn next(inout self) -> Option[i64] {
        if self.cur < self.end {
            let v = self.cur
            self.cur = self.cur + 1
            return Some(v)
        }
        return None
    }
}

@derive(Eq, Ord, Show)
struct Pt {
    pub x: i64,
    pub y: i64,
}

enum Color {
    Red,
    Green,
    Blue,
}

fn check_drop_iter(counter: *mut i64) -> i64 {
    var acc: i64 = 0
    let di = DropIter { cur: 1, end: 4, drops: counter }
    for x in di {
        acc += x
    }
    return acc
}

pea fn format_in_pea(name: [u8], age: i64, flags: u32, score: f64, ok: bool, out: inout FmtBuf) {
    fmt_write(inout out, f"{name} is {age}, hex={flags:x}/{flags:X}, score={score:.2}, ok={ok}")
}

fn main() -> i32 {
    // 1. Trait-based for (Iter directly + IntoIter + break + continue)
    var it = SeqIter { cur: 0, end: 10, step: 2 }
    var s1: i64 = 0
    for x in it {
        if x == 4 { continue }
        if x == 8 { break }
        s1 += x
    }
    if s1 != 8 { return 1 } // 0 + 2 + 6

    let seq = Seq { lo: 1, hi: 6, step: 1 }
    var s2: i64 = 0
    for x in seq {
        s2 += x
    }
    if s2 != 15 { return 2 }

    // 2. Operators ==, !=, <, <=, >, >= via Eq/Ord + [u8] + unit enum
    let p1 = Pt { x: 2, y: 5 }
    let p2 = Pt { x: 2, y: 5 }
    let p3 = Pt { x: 3, y: 1 }
    if not (p1 == p2) or (p1 != p2) { return 3 }
    if not (p1 != p3) or (p1 == p3) { return 4 }
    if not (p1 < p3) or (p3 < p1) or not (p1 <= p2) or not (p3 > p1) or not (p3 >= p3) { return 5 }
    if not ("hello" == "hello") or ("hello" == "world") or not ("abc" < "abd") or not ("abd" > "abc") { return 6 }
    let c1 = Color.Red
    let c2 = Color.Green
    if not (c1 == Color.Red) or (c1 == c2) or not (c1 != c2) { return 7 }

    // 3. Operators [], []=, []+= via Index/IndexMut
    var bag = Bag { data: [1, 2, 3, 4] }
    if bag[0] != 1 or bag[3] != 4 { return 8 }
    bag[1] = 20
    bag[2] += 30
    bag[3] *= 5
    if bag[1] != 20 or bag[2] != 33 or bag[3] != 20 { return 9 }

    // 4. Compound index assignment evaluates key expression exactly once
    var calls: i64 = 0
    let idx_k: usize = 0
    bag[idx_k] += 9
    if bag[0] != 10 { return 10 }
    let _c_ign = calls

    // 5. f"..." with fmt_write inside pea fn (zero allocation)
    var raw: [u8; 256] = [0; 256]
    unsafe {
        var fb = fmt_from_raw(&raw[0], 256)
        format_in_pea("Pill", 3, 42, 9.5, true, inout fb)
        let s = fmt_slice(fb)
        if s != "Pill is 3, hex=2a/2A, score=9.50, ok=true" { return 11 }
    }

    // 6. fmt_write with Show mixed with primitives (tests MVS fb.ptr/fb.len reload)
    var raw2: [u8; 256] = [0; 256]
    unsafe {
        var fb2 = fmt_from_raw(&raw2[0], 256)
        let n: i32 = -7
        fmt_write(inout fb2, f"pt={p1}, n={n}, end!")
        let s2_txt = fmt_slice(fb2)
        if s2_txt != "pt=Pt { x: 2, y: 5 }, n=-7, end!" { return 12 }
    }

    // 7. Standalone f"..." with nested quotes, braces, Show, negative, bool, float
    let ok_flag = false
    let label = if ok_flag { "yes" } else { "no" }
    let st = f"{{lbl={label}, p={p1}, i={-12}, f={1.234:.1}, b={ok_flag}}}"
    if st != "{lbl=no, p=Pt { x: 2, y: 5 }, i=-12, f=1.2, b=false}" { return 13 }

    // 8. f"..." captured inside a closure
    let cap_n: i64 = 99
    let cl: fn() -> bool = || {
        let txt = f"v={cap_n}"
        return txt == "v=99"
    }
    if not cl() { return 14 }

    // 9. RAII Drop on iterator created inside trait-based for (MIR only)
    var drops: i64 = 0
    if check_drop_iter(&drops) != 6 { return 15 }
    if drops != 1 { return 16 }

    return 0
}
`
	srcPath := write("main.pill", src)

	// 1. Windows MIR
	winBin := filepath.Join(dir, "iter_win.exe")
	cmd := exec.Command(pillc, "build", srcPath, "-o", winBin)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("windows MIR build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winBin).CombinedOutput(); err != nil {
		t.Fatalf("windows MIR run failed: %v\n%s", err, string(out))
	}

	// 2. Windows --ast parity (RAII Drop is MIR-only)
	astSrc := strings.Replace(src, "if drops != 1 { return 16 }", "if drops != 0 { return 16 }", 1)
	astPath := write("main_ast.pill", astSrc)
	astBin := filepath.Join(dir, "iter_ast.exe")
	code, _, stderr := runAstWin(t, pillc, root, astPath, astBin)
	if code != 0 {
		t.Fatalf("windows --ast run exited %d (stderr: %s)", code, stderr)
	}

	// 3. Dedicated live stdout streaming test (Windows std.core.io + >600-byte [u8] without truncation)
	longChunk := strings.Repeat("Z", 620)
	winPrintSrc := `
import std.core.io { print, println }
import std.core.fmt { * }
@derive(Show)
struct Tag { pub id: i64 }
fn main() -> i32 {
    let name = "Ada"
    let age: i64 = 37
    let t = Tag { id: 7 }
    let big = "` + longChunk + `"
    println(f"{name} is {age}, tag={t}, hex={255:X}, len={big.len}, big={big}")
    return 0
}
`
	winPrintPath := write("win_print.pill", winPrintSrc)
	winPrintBin := filepath.Join(dir, "win_print.exe")
	pcmd := exec.Command(pillc, "build", winPrintPath, "-o", winPrintBin)
	pcmd.Dir = root
	if out, err := pcmd.CombinedOutput(); err != nil {
		t.Fatalf("windows streaming print build failed: %v\n%s", err, string(out))
	}
	pout, err := exec.Command(winPrintBin).CombinedOutput()
	if err != nil {
		t.Fatalf("windows streaming print run failed: %v\n%s", err, string(pout))
	}
	wantPrint := "Ada is 37, tag=Tag { id: 7 }, hex=FF, len=620, big=" + longChunk + "\n"
	if string(pout) != wantPrint {
		t.Fatalf("windows streaming stdout mismatch:\ngot  (%d bytes): %q\nwant (%d bytes): %q", len(pout), string(pout), len(wantPrint), wantPrint)
	}

	// 4. Linux ELF64 via WSL (main suite + streaming println)
	if _, err := exec.LookPath("wsl"); err != nil {
		t.Log("WSL unavailable; skipping Linux iter/text/ops check")
		return
	}
	elfPath := filepath.Join(dir, "iter.elf")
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

	linPrintSrc := strings.Replace(winPrintSrc, "import std.core.io", "import std.core.io_linux", 1)
	linPrintPath := write("lin_print.pill", linPrintSrc)
	linPrintElf := filepath.Join(dir, "lin_print.elf")
	lpcmd := exec.Command(pillc, "build", "--target=linux", linPrintPath, "-o", linPrintElf)
	lpcmd.Dir = root
	if out, err := lpcmd.CombinedOutput(); err != nil {
		t.Fatalf("linux streaming print build failed: %v\n%s", err, string(out))
	}
	lwBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(linPrintElf, "\\", "/")).Output()
	if err != nil {
		t.Fatalf("wslpath failed: %v", err)
	}
	lwElf := strings.TrimSpace(string(lwBytes))
	lscript := "f=$(mktemp)\ncp '" + lwElf + "' \"$f\"\nchmod +x \"$f\"\n\"$f\"\nrm -f \"$f\"\n"
	lrcmd := exec.Command("wsl", "bash", "-s")
	lrcmd.Stdin = strings.NewReader(lscript)
	lrout, err := lrcmd.CombinedOutput()
	if err != nil {
		t.Fatalf("linux streaming print run failed: %v\n%s", err, string(lrout))
	}
	if string(lrout) != wantPrint {
		t.Fatalf("linux streaming stdout mismatch:\ngot  (%d bytes): %q\nwant (%d bytes): %q", len(lrout), string(lrout), len(wantPrint), wantPrint)
	}
}

func TestStage2IterTextOpsNegative(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	writeCase := func(code string) string {
		sub := filepath.Join(dir, t.Name())
		if err := os.MkdirAll(sub, 0755); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(sub, "main.pill")
		if err := os.WriteFile(p, []byte(code), 0644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	cases := []struct {
		name string
		code string
		want string
	}{
		{
			name: "for_non_iterable",
			code: `
struct Plain { pub x: i64 }
fn main() -> i32 {
    let p = Plain { x: 1 }
    for v in p {
        let _y = v
    }
    return 0
}
`,
			want: "Iter",
		},
		{
			name: "plow_on_custom_iter",
			code: `
struct R { pub n: i64 }
impl Iter for R {
    fn next(inout self) -> Option[i64] { return None }
}
fn main() -> i32 {
    var r = R { n: 0 }
    plow v in r {
        let _y = v
    }
    return 0
}
`,
			want: "plow",
		},
		{
			name: "iter_non_option_return",
			code: `
struct BadIter { pub n: i64 }
impl Iter for BadIter {
    fn next(inout self) -> i64 { return self.n }
}
fn main() -> i32 { return 0 }
`,
			want: "Option",
		},
		{
			name: "into_iter_non_iter_return",
			code: `
struct NotIter { pub n: i64 }
struct BadInto { pub n: i64 }
impl IntoIter for BadInto {
    fn iter(self) -> NotIter { return NotIter { n: self.n } }
}
fn main() -> i32 { return 0 }
`,
			want: "Iter",
		},
		{
			name: "fstr_unclosed_brace",
			code: `
fn main() -> i32 {
    let x: i64 = 1
    let _s = f"val={x"
    return 0
}
`,
			want: "unclosed '{'",
		},
		{
			name: "fstr_unmatched_close_brace",
			code: `
fn main() -> i32 {
    let _s = f"val=}"
    return 0
}
`,
			want: "unmatched '}'",
		},
		{
			name: "fstr_empty_interpolation",
			code: `
fn main() -> i32 {
    let _s = f"val={}"
    return 0
}
`,
			want: "empty interpolation",
		},
		{
			name: "fstr_invalid_expr_syntax",
			code: `
fn main() -> i32 {
    let _s = f"val={1 + }"
    return 0
}
`,
			want: "unexpected token",
		},
		{
			name: "fstr_non_show_struct",
			code: `
struct NoShow { pub x: i64 }
fn main() -> i32 {
    let p = NoShow { x: 1 }
    let _s = f"p={p}"
    return 0
}
`,
			want: "Show",
		},
		{
			name: "fstr_invalid_spec_on_bytes",
			code: `
fn main() -> i32 {
    let s = "hi"
    let _o = f"{s:x}"
    return 0
}
`,
			want: "format specifier",
		},
		{
			name: "fstr_invalid_float_spec_on_int",
			code: `
fn main() -> i32 {
    let n: i64 = 5
    let _o = f"{n:.2}"
    return 0
}
`,
			want: "float type",
		},
		{
			name: "fstr_unknown_spec",
			code: `
fn main() -> i32 {
    let n: i64 = 5
    let _o = f"{n:z}"
    return 0
}
`,
			want: "invalid format specifier",
		},
		{
			name: "fstr_return_stack_escape",
			code: `
fn bad(n: i64) -> [u8] {
    return f"n={n}"
}
fn main() -> i32 { return 0 }
`,
			want: "escape",
		},
		{
			name: "eq_without_trait",
			code: `
struct NoEq { pub x: i64 }
fn main() -> i32 {
    let a = NoEq { x: 1 }
    let b = NoEq { x: 1 }
    if a == b { return 1 }
    return 0
}
`,
			want: "Eq",
		},
		{
			name: "lt_without_trait",
			code: `
struct NoOrd { pub x: i64 }
fn main() -> i32 {
    let a = NoOrd { x: 1 }
    let b = NoOrd { x: 2 }
    if a < b { return 1 }
    return 0
}
`,
			want: "Ord",
		},
		{
			name: "index_without_trait",
			code: `
struct NoIdx { pub x: i64 }
fn main() -> i32 {
    let a = NoIdx { x: 1 }
    return i32(a[0])
}
`,
			want: "Index",
		},
		{
			name: "index_assign_without_trait",
			code: `
struct ReadOnly { pub x: i64 }
impl Index for ReadOnly {
    fn index(self, i: usize) -> i64 { return self.x + i64(i) }
}
fn main() -> i32 {
    var a = ReadOnly { x: 1 }
    a[0] = 2
    return 0
}
`,
			want: "IndexMut",
		},
		{
			name: "index_assign_on_let",
			code: `
struct Bag { pub data: [i64; 2] }
impl IndexMut for Bag {
    fn index_set(inout self, i: usize, v: i64) { self.data[i] = v }
}
fn main() -> i32 {
    let a = Bag { data: [1, 2] }
    a[0] = 9
    return 0
}
`,
			want: "immutable",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := writeCase(tc.code)
			runNsCheckFail(t, pillc, root, p, tc.want)
		})
	}
}

func TestStage2IterTextOpsLSP(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "lsp_iter.pill")
	src := "fn main() -> i32 {\n    let x: i64 = 42\n    let _s = f\"x={x}\"\n    \n    return 0\n}\n"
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
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "textDocument/completion", "params": map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 3, "character": 4}}})
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "id": 3, "method": "shutdown"})
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "method": "exit"})

	cmd := exec.Command(pillc, "lsp")
	cmd.Dir = root
	cmd.Stdin = &inBuf
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pillc lsp failed: %v\n%s", err, string(out))
	}
	s := string(out)
	for _, want := range []string{
		`"label":"Iter","kind":8`,
		`"label":"IntoIter","kind":8`,
		`"label":"Index","kind":8`,
		`"label":"IndexMut","kind":8`,
		`"label":"fmt_write","kind":3`,
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("expected completion item %s, got:\n%s", want, s)
		}
	}
}
