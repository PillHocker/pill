package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Every compound assignment must work in both backends, for register and memory targets.
func TestCompoundAssignBothBackends(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "compound.pill")
	// main returns the number of the first failing check, or 0.
	prog := `
struct Box { v: i64, w: u8 }

fn apply(op: i64, start: i64, rhs: i64) -> i64 {
	var x = start
	if op == 0 { x += rhs }
	if op == 1 { x -= rhs }
	if op == 2 { x *= rhs }
	if op == 3 { x /= rhs }
	if op == 4 { x %= rhs }
	if op == 5 { x &= rhs }
	if op == 6 { x |= rhs }
	if op == 7 { x ^= rhs }
	return x
}

fn by_const(op: i64, start: i64) -> i64 {
	var x = start
	if op == 4 { x %= 7 }
	if op == 5 { x &= 7 }
	if op == 6 { x |= 7 }
	if op == 7 { x ^= 7 }
	return x
}

fn by_expr(op: i64, start: i64, a: i64) -> i64 {
	var x = start
	if op == 4 { x %= apply(0, a, 4) }
	if op == 5 { x &= apply(0, a, 4) }
	if op == 6 { x |= apply(0, a, 4) }
	if op == 7 { x ^= apply(0, a, 4) }
	return x
}

fn umod(start: u64, rhs: u64) -> u64 {
	var x = start
	x %= rhs
	return x
}

fn field(op: i64, start: i64, rhs: i64) -> i64 {
	var b = Box { v: start, w: 200 }
	if op == 4 { b.v %= rhs }
	if op == 5 { b.v &= rhs }
	if op == 6 { b.v |= rhs }
	if op == 7 { b.v ^= rhs }
	b.w ^= 255
	return b.v + i64(b.w)
}

fn main() -> i32 {
	if apply(0, 100, 7) != 107 { return 1 }
	if apply(1, 100, 7) != 93 { return 2 }
	if apply(2, 100, 7) != 700 { return 3 }
	if apply(3, 100, 7) != 14 { return 4 }
	if apply(4, 100, 7) != 2 { return 5 }
	if apply(5, 100, 7) != 4 { return 6 }
	if apply(6, 100, 7) != 103 { return 7 }
	if apply(7, 100, 7) != 99 { return 8 }
	if apply(4, 0 - 100, 7) != 0 - 2 { return 9 }
	if by_const(4, 100) != 2 { return 10 }
	if by_const(5, 100) != 4 { return 11 }
	if by_const(6, 100) != 103 { return 12 }
	if by_const(7, 100) != 99 { return 13 }
	if by_expr(4, 100, 3) != 2 { return 14 }
	if by_expr(5, 100, 3) != 4 { return 15 }
	if by_expr(6, 100, 3) != 103 { return 16 }
	if by_expr(7, 100, 3) != 99 { return 17 }
	if umod(18446744073709551615, 10) != 5 { return 18 }
	if field(4, 100, 7) != 57 { return 19 }
	if field(5, 100, 7) != 59 { return 20 }
	if field(6, 100, 7) != 158 { return 21 }
	if field(7, 100, 7) != 154 { return 22 }
	return 0
}
`
	if err := os.WriteFile(src, []byte(prog), 0644); err != nil {
		t.Fatal(err)
	}
	for _, backend := range []string{"--ast", "--mir"} {
		exe := filepath.Join(dir, "compound"+backend+".exe")
		if out, err := exec.Command(pillc, "build", backend, src, "-o", exe).CombinedOutput(); err != nil {
			t.Fatalf("build %s failed: %v\n%s", backend, err, out)
		}
		if got := exitCode(t, exec.Command(exe)); got != 0 {
			t.Errorf("%s: check %d failed", backend, got)
		}
	}
}
