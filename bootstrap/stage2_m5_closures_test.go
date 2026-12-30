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

func TestStage2ClosuresWinLinuxAndAst(t *testing.T) {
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

	write("mod_fn.pill", `
pub fn double(x: i64) -> i64 {
    return x * 2
}

pub fn sum6(a: i64, b: i64, c: i64, d: i64, e: i64, f: i64) -> i64 {
    return a + b * 2 + c * 3 + d * 4 + e * 5 + f * 6
}
`)

	src := `
import mod_fn

effect Ops {
    fn op(x: i64) -> i64
}

struct Pair {
    pub a: i64,
    pub b: i64,
}

struct Job {
    pub run: fn(i64) -> i64,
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

fn inc(x: i64) -> i64 {
    return x + 1
}

fn sq(x: i64) -> i64 {
    return x * x
}

fn ops_times_three(x: i64) -> i64 {
    return x * 3
}

fn apply_generic[T, U](x: T, f: fn(T) -> U) -> U {
    return f(x)
}

fn apply_no_alloc(x: i64, f: fn(i64) -> i64 / no_alloc) -> i64 / no_alloc {
    return f(x)
}

fn call_borrowed(f: fn(i64) -> i64, x: i64) -> i64 {
    return f(x)
}

fn call_ops(x: i64, f: fn(i64) -> i64 / Ops) -> i64 / Ops {
    return f(x)
}

pea fn pea_borrow(k: i64) -> i64 {
    let reader: fn(i64) -> i64 / no_alloc = |x| x + k
    var total: i64 = 0
    {
        let accum: fn(i64) / no_alloc = |v| {
            total = total + v
        }
        accum(reader(3))
        accum(reader(7))
    }
    return total
}

fn sort_with(xs: inout [i64; 4], cmp: fn(i64, i64) -> bool) {
    var i: usize = 0
    while i < 4 {
        var j: usize = i + 1
        while j < 4 {
            if cmp(xs[j], xs[i]) {
                let tmp = xs[i]
                xs[i] = xs[j]
                xs[j] = tmp
            }
            j += 1
        }
        i += 1
    }
}

fn make_adder(k: i64) -> own fn(i64) -> i64 {
    return move |x: i64| x + k
}

fn make_counter(start: i64) -> own fn() -> i64 {
    var c = start
    return move || {
        c = c + 1
        return c
    }
}

fn make_curried(a: i64) -> own fn(i64) -> own fn(i64) -> i64 {
    return move |b: i64| {
        return move |c: i64| a * 100 + b * 10 + c
    }
}

fn pick_branch(flag: bool, k: i64) -> own fn(i64) -> i64 {
    if flag {
        return move |x: i64| x + k
    } else {
        return move |x: i64| x * k
    }
}

fn pair_map(p: Pair, f: fn(Pair) -> Pair) -> Pair {
    return f(p)
}

fn float_apply(x: f64, f: fn(f64) -> f64) -> f64 {
    return f(x)
}

fn check_drop_scope_and_reassign(counter: *mut i64) -> i64 {
    {
        let d1 = DropTrack { ptr: counter }
        var f: own fn(i64) -> i64 = move |x: i64| {
            let _k = d1.ptr
            return x + 1
        }
        if f(9) != 10 { return 100 }
        let d2 = DropTrack { ptr: counter }
        f = move |x: i64| {
            let _k = d2.ptr
            return x + 2
        }
        let mid = unsafe { *counter }
        if mid != 1 { return 101 }
        if f(9) != 11 { return 102 }
    }
    return 0
}

fn check_borrow_own_drop(counter: *mut i64) -> i64 {
    {
        let d = DropTrack { ptr: counter }
        let f: own fn(i64) -> i64 = move |x: i64| {
            let _k = d.ptr
            return x + 5
        }
        if call_borrowed(f, 10) != 15 { return 100 }
        if f(20) != 25 { return 101 }
    }
    return 0
}

fn main() -> i32 {
    // 1. Bare fn refs, module-qualified fn refs, 6-arg indirect call (Linux RDI/RSI check)
    let f1: fn(i64) -> i64 = inc
    if f1(41) != 42 { return 1 }
    let mf: fn(i64) -> i64 = mod_fn.double
    if mf(21) != 42 { return 2 }
    let s6: fn(i64, i64, i64, i64, i64, i64) -> i64 = mod_fn.sum6
    if s6(1, 2, 3, 4, 5, 6) != 91 { return 3 }

    // 2. Struct fn field & fixed array of fn values
    let job = Job { run: sq }
    if job.run(6) != 36 { return 4 }
    let fns: [fn(i64) -> i64; 2] = [inc, sq]
    if fns[0](4) != 5 or fns[1](4) != 16 { return 5 }

    // 3. Borrowing closures in pea fn and pea block
    if pea_borrow(5) != 20 { return 6 }
    let pea_v = pea {
        let base: i64 = 100
        let f: fn(i64) -> i64 / no_alloc = |x| x + base
        f(23)
    }
    if pea_v != 123 { return 7 }

    // 4. Comparator sort + immediately-invoked closure
    var xs: [i64; 4] = [3, 1, 4, 2]
    let desc = true
    sort_with(inout xs, |a, b| {
        if desc { return a > b }
        return a < b
    })
    if xs[0] != 4 or xs[1] != 3 or xs[2] != 2 or xs[3] != 1 { return 8 }
    let iife = (|x: i64| x + 1)(5)
    if iife != 6 { return 9 }

    // 5. Generic higher-order inference
    if apply_generic(10, |n| n * 3) != 30 { return 10 }

    // 6. Owning move closures: factory, stateful counter, nested curried, heterogeneous if/else
    let add7 = make_adder(7)
    if add7(35) != 42 { return 11 }
    let ctr = make_counter(5)
    if ctr() != 6 or ctr() != 7 or ctr() != 8 { return 12 }
    let cur = make_curried(3)
    let cur2 = cur(4)
    if cur2(5) != 345 { return 13 }
    let p_add = pick_branch(true, 10)
    let p_mul = pick_branch(false, 10)
    if p_add(4) != 14 or p_mul(4) != 40 { return 14 }

    // 7. Borrowing own fn into fn without consuming
    if call_borrowed(add7, 3) != 10 { return 15 }
    if add7(4) != 11 { return 16 }

    // 8. Effectful fn(...) / Ops under ply Ops(...)
    let ef: fn(i64) -> i64 / Ops = |x| Ops.op(x) + 1
    let er = ply Ops(ops_times_three) {
        call_ops(10, ef)
    }
    if er != 31 { return 17 }

    // 9. fn(...) / no_alloc in pea fn
    let na_res = pea {
        apply_no_alloc(12, inc)
    }
    if na_res != 13 { return 18 }

    // 10. Floats and aggregate structs through closures
    let d_scale: f64 = 2.5
    let fr = float_apply(4.0, |v| v * d_scale + 1.0)
    if fr != 11.0 { return 19 }
    let bias: i64 = 5
    let pr = pair_map(Pair { a: 2, b: 3 }, |p| Pair { a: p.a + bias, b: p.b * 2 })
    if pr.a != 7 or pr.b != 6 { return 20 }

    // 11. RAII Drop verification for own fn (MIR only)
    var d1: i64 = 0
    if check_drop_scope_and_reassign(&d1) != 0 { return 21 }
    if d1 != 2 { return 21 }
    var d2: i64 = 0
    if check_borrow_own_drop(&d2) != 0 { return 22 }
    if d2 != 1 { return 22 }

    return 0
}
`
	srcPath := write("main.pill", src)

	// 1. Windows MIR
	winBin := filepath.Join(dir, "closures_win.exe")
	cmd := exec.Command(pillc, "build", srcPath, "-o", winBin)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("windows MIR build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winBin).CombinedOutput(); err != nil {
		t.Fatalf("windows MIR run failed: %v\n%s", err, string(out))
	}

	// 2. Windows --ast parity (RAII Drop is MIR-only)
	astSrc := strings.Replace(src, "if mid != 1 { return 101 }", "if mid != 0 { return 101 }", 1)
	astSrc = strings.Replace(astSrc, "if d1 != 2 { return 21 }", "if d1 != 0 { return 21 }", 1)
	astSrc = strings.Replace(astSrc, "if d2 != 1 { return 22 }", "if d2 != 0 { return 22 }", 1)
	astPath := write("main_ast.pill", astSrc)
	astBin := filepath.Join(dir, "closures_ast.exe")
	code, _, stderr := runAstWin(t, pillc, root, astPath, astBin)
	if code != 0 {
		t.Fatalf("windows --ast run exited %d (stderr: %s)", code, stderr)
	}

	// 3. Linux ELF64 via WSL
	if _, err := exec.LookPath("wsl"); err != nil {
		t.Log("WSL unavailable; skipping Linux closures check")
		return
	}
	elfPath := filepath.Join(dir, "closures.elf")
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

func TestStage2ClosuresNegative(t *testing.T) {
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
			name: "borrowing_closure_escape_local",
			code: `
fn bad() -> fn(i64) -> i64 {
    let x: i64 = 10
    return |n: i64| n + x
}
fn main() -> i32 { return 0 }
`,
			want: "escape",
		},
		{
			name: "borrowing_closure_escape_param",
			code: `
fn bad(x: i64) -> fn(i64) -> i64 {
    return |n: i64| n + x
}
fn main() -> i32 { return 0 }
`,
			want: "escape",
		},
		{
			name: "borrowing_closure_escape_outer_var",
			code: `
fn main() -> i32 {
    var f: fn(i64) -> i64 = |n: i64| { return n }
    {
        let x: i64 = 5
        f = |n: i64| n + x
    }
    if f(1) != 6 { return 1 }
    return 0
}
`,
			want: "does not live long enough",
		},
		{
			name: "mutate_captured_local_invalidates_closure",
			code: `
fn main() -> i32 {
    var x: i64 = 5
    let f: fn(i64) -> i64 = |n: i64| n + x
    x = 10
    if f(1) != 11 { return 1 }
    return 0
}
`,
			want: "after its source",
		},
		{
			name: "mutate_immutable_capture",
			code: `
fn main() -> i32 {
    let x: i64 = 5
    let f: fn() = || {
        x = 6
    }
    f()
    return 0
}
`,
			want: "immutable",
		},
		{
			name: "borrowing_closure_to_own_fn",
			code: `
fn main() -> i32 {
    let x: i64 = 5
    let f: own fn(i64) -> i64 = |n: i64| n + x
    return i32(f(1))
}
`,
			want: "move",
		},
		{
			name: "use_after_move_own_fn",
			code: `
fn consume(f: sink own fn(i64) -> i64) -> i64 { return f(1) }
fn main() -> i32 {
    let k: i64 = 3
    let f: own fn(i64) -> i64 = move |x: i64| x + k
    let _a = consume(f)
    let _b = f(2)
    return 0
}
`,
			want: "moved",
		},
		{
			name: "use_after_move_captured_owned",
			code: `
struct Res { pub v: i64 }
impl Drop for Res { fn drop(sink self) {} }
fn main() -> i32 {
    let r = Res { v: 10 }
    let f: own fn() -> i64 = move || r.v
    let _x = r.v
    let _y = f()
    return 0
}
`,
			want: "moved",
		},
		{
			name: "move_closure_captures_local_slice_view",
			code: `
fn main() -> i32 {
    let arr: [i64; 3] = [1, 2, 3]
    let s = arr[0..3]
    let f: own fn() -> i64 = move || s[0]
    return i32(f())
}
`,
			want: "escape",
		},
		{
			name: "allocating_move_closure_in_pea",
			code: `
pea fn bad(k: i64) -> i64 {
    let f: own fn(i64) -> i64 = move |x: i64| x + k
    return f(1)
}
fn main() -> i32 { return 0 }
`,
			want: "no_alloc",
		},
		{
			name: "call_non_no_alloc_fn_in_pea",
			code: `
pea fn bad(f: fn(i64) -> i64) -> i64 {
    return f(1)
}
fn main() -> i32 { return 0 }
`,
			want: "no_alloc",
		},
		{
			name: "pass_allocating_fn_to_no_alloc_param",
			code: `
extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, f: u32, b: u64) -> *mut u8
fn alloc_fn(x: i64) -> i64 {
    unsafe {
        let _p = HeapAlloc(GetProcessHeap(), 0, 8)
    }
    return x
}
fn run(f: fn(i64) -> i64 / no_alloc) -> i64 {
    return f(1)
}
fn main() -> i32 {
    return i32(run(alloc_fn))
}
`,
			want: "no_alloc",
		},
		{
			name: "pass_effectful_fn_to_pure_fn",
			code: `
effect Ops { fn op(x: i64) -> i64 }
fn eff_fn(x: i64) -> i64 / Ops { return Ops.op(x) }
fn run(f: fn(i64) -> i64) -> i64 { return f(1) }
fn main() -> i32 {
    return i32(run(eff_fn))
}
`,
			want: "effect",
		},
		{
			name: "pass_eff_a_to_eff_b",
			code: `
effect EffA { fn a(x: i64) -> i64 }
effect EffB { fn b(x: i64) -> i64 }
fn fa(x: i64) -> i64 / EffA { return EffA.a(x) }
fn run(f: fn(i64) -> i64 / EffB) -> i64 / EffB { return f(1) }
fn main() -> i32 {
    return i32(run(fa))
}
`,
			want: "effect",
		},
		{
			name: "extern_fn_as_safe_fn_value",
			code: `
extern "C" fn GetProcessHeap() -> i64
fn main() -> i32 {
    let f: fn() -> i64 = GetProcessHeap
    let _x = f()
    return 0
}
`,
			want: "extern",
		},
		{
			name: "uninferrable_closure_param",
			code: `
fn main() -> i32 {
    let f = |x| x + 1
    let _y = f(2)
    return 0
}
`,
			want: "infer",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := writeCase(tc.code)
			runNsCheckFail(t, pillc, root, p, tc.want)
		})
	}
}

func TestStage2ClosuresLSP(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "lsp_clos.pill")
	src := "fn main() -> i32 {\n    \n    return 0\n}\n"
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
	send(&inBuf, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "textDocument/completion", "params": map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 1, "character": 4}}})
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
	if !strings.Contains(s, `"label":"own","kind":14`) {
		t.Fatalf("expected completion item own with kind 14, got:\n%s", s)
	}
	if !strings.Contains(s, `"label":"move","kind":14`) {
		t.Fatalf("expected completion item move with kind 14, got:\n%s", s)
	}
}
