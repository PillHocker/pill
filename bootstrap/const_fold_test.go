package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Division, remainder and ordering of known constants must respect signedness, including values of 2^63 and up.
func TestConstFoldSignedness(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "fold.pill")
	// Returns 0, or n / 100+n when the arithmetic / ordering of pair n is wrong.
	prog := `
fn main() -> i32 {
	let a1: u64 = 18446744073709551615
	let b1: u64 = 10
	let q1: u64 = 1844674407370955161
	let r1: u64 = 5
	if a1 / b1 != q1 or a1 % b1 != r1 { return 1 }
	if (a1 < b1) != false or (a1 <= b1) != false or (a1 > b1) != true or (a1 >= b1) != true { return 101 }
	let a2: u64 = 18446744073709551615
	let b2: u64 = 1
	let q2: u64 = 18446744073709551615
	let r2: u64 = 0
	if a2 / b2 != q2 or a2 % b2 != r2 { return 2 }
	if (a2 < b2) != false or (a2 <= b2) != false or (a2 > b2) != true or (a2 >= b2) != true { return 102 }
	let a3: u64 = 9223372036854775808
	let b3: u64 = 3
	let q3: u64 = 3074457345618258602
	let r3: u64 = 2
	if a3 / b3 != q3 or a3 % b3 != r3 { return 3 }
	if (a3 < b3) != false or (a3 <= b3) != false or (a3 > b3) != true or (a3 >= b3) != true { return 103 }
	let a4: u64 = 1
	let b4: u64 = 18446744073709551615
	let q4: u64 = 0
	let r4: u64 = 1
	if a4 / b4 != q4 or a4 % b4 != r4 { return 4 }
	if (a4 < b4) != true or (a4 <= b4) != true or (a4 > b4) != false or (a4 >= b4) != false { return 104 }
	let a5: u64 = 18446744073709551615
	let b5: u64 = 18446744073709551615
	let q5: u64 = 1
	let r5: u64 = 0
	if a5 / b5 != q5 or a5 % b5 != r5 { return 5 }
	if (a5 < b5) != false or (a5 <= b5) != true or (a5 > b5) != false or (a5 >= b5) != true { return 105 }
	let a6: u64 = 7
	let b6: u64 = 2
	let q6: u64 = 3
	let r6: u64 = 1
	if a6 / b6 != q6 or a6 % b6 != r6 { return 6 }
	if (a6 < b6) != false or (a6 <= b6) != false or (a6 > b6) != true or (a6 >= b6) != true { return 106 }
	let a7: u64 = 9223372036854775807
	let b7: u64 = 9223372036854775808
	let q7: u64 = 0
	let r7: u64 = 9223372036854775807
	if a7 / b7 != q7 or a7 % b7 != r7 { return 7 }
	if (a7 < b7) != true or (a7 <= b7) != true or (a7 > b7) != false or (a7 >= b7) != false { return 107 }
	let a8: usize = 18446744073709551615
	let b8: usize = 7
	let q8: usize = 2635249153387078802
	let r8: usize = 1
	if a8 / b8 != q8 or a8 % b8 != r8 { return 8 }
	if (a8 < b8) != false or (a8 <= b8) != false or (a8 > b8) != true or (a8 >= b8) != true { return 108 }
	let a9: usize = 5
	let b9: usize = 18446744073709551615
	let q9: usize = 0
	let r9: usize = 5
	if a9 / b9 != q9 or a9 % b9 != r9 { return 9 }
	if (a9 < b9) != true or (a9 <= b9) != true or (a9 > b9) != false or (a9 >= b9) != false { return 109 }
	let a10: u32 = 4294967295
	let b10: u32 = 10
	let q10: u32 = 429496729
	let r10: u32 = 5
	if a10 / b10 != q10 or a10 % b10 != r10 { return 10 }
	if (a10 < b10) != false or (a10 <= b10) != false or (a10 > b10) != true or (a10 >= b10) != true { return 110 }
	let a11: u32 = 3
	let b11: u32 = 4294967295
	let q11: u32 = 0
	let r11: u32 = 3
	if a11 / b11 != q11 or a11 % b11 != r11 { return 11 }
	if (a11 < b11) != true or (a11 <= b11) != true or (a11 > b11) != false or (a11 >= b11) != false { return 111 }
	let a12: i64 = 0 - 100
	let b12: i64 = 7
	let q12: i64 = 0 - 14
	let r12: i64 = 0 - 2
	if a12 / b12 != q12 or a12 % b12 != r12 { return 12 }
	if (a12 < b12) != true or (a12 <= b12) != true or (a12 > b12) != false or (a12 >= b12) != false { return 112 }
	let a13: i64 = 100
	let b13: i64 = 0 - 7
	let q13: i64 = 0 - 14
	let r13: i64 = 2
	if a13 / b13 != q13 or a13 % b13 != r13 { return 13 }
	if (a13 < b13) != false or (a13 <= b13) != false or (a13 > b13) != true or (a13 >= b13) != true { return 113 }
	let a14: i64 = 0 - 1
	let b14: i64 = 1
	let q14: i64 = 0 - 1
	let r14: i64 = 0
	if a14 / b14 != q14 or a14 % b14 != r14 { return 14 }
	if (a14 < b14) != true or (a14 <= b14) != true or (a14 > b14) != false or (a14 >= b14) != false { return 114 }
	let a15: i64 = 1
	let b15: i64 = 0 - 1
	let q15: i64 = 0 - 1
	let r15: i64 = 0
	if a15 / b15 != q15 or a15 % b15 != r15 { return 15 }
	if (a15 < b15) != false or (a15 <= b15) != false or (a15 > b15) != true or (a15 >= b15) != true { return 115 }
	let a16: i64 = 0 - 5
	let b16: i64 = 0 - 5
	let q16: i64 = 1
	let r16: i64 = 0
	if a16 / b16 != q16 or a16 % b16 != r16 { return 16 }
	if (a16 < b16) != false or (a16 <= b16) != true or (a16 > b16) != false or (a16 >= b16) != true { return 116 }
	let a17: i32 = 0 - 100
	let b17: i32 = 7
	let q17: i32 = 0 - 14
	let r17: i32 = 0 - 2
	if a17 / b17 != q17 or a17 % b17 != r17 { return 17 }
	if (a17 < b17) != true or (a17 <= b17) != true or (a17 > b17) != false or (a17 >= b17) != false { return 117 }
	let a18: i32 = 0 - 1
	let b18: i32 = 1
	let q18: i32 = 0 - 1
	let r18: i32 = 0
	if a18 / b18 != q18 or a18 % b18 != r18 { return 18 }
	if (a18 < b18) != true or (a18 <= b18) != true or (a18 > b18) != false or (a18 >= b18) != false { return 118 }
	return 0
}
`
	if err := os.WriteFile(src, []byte(prog), 0644); err != nil {
		t.Fatal(err)
	}
	for _, backend := range []string{"--mir", "--ast"} {
		exe := filepath.Join(dir, "fold"+backend+".exe")
		if out, err := exec.Command(pillc, "build", backend, src, "-o", exe).CombinedOutput(); err != nil {
			t.Fatalf("build %s failed: %v\n%s", backend, err, out)
		}
		if got := exitCode(t, exec.Command(exe)); got != 0 {
			t.Errorf("%s: check %d failed", backend, got)
		}
	}
}
