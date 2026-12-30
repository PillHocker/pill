package main

import (
	"fmt"
	"math"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestStage1DivModAllConstants checks signed/unsigned 64-bit and 32-bit constant
// division and remainder for every divisor in [-300, 300] (excluding 0), powers
// of two +/- 1, and type limits, on edge values plus 10,000 LCG values each.
func TestStage1DivModAllConstants(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	// Build divisor lists
	var s64Divs []int64
	for d := int64(-300); d <= 300; d++ {
		if d != 0 {
			s64Divs = append(s64Divs, d)
		}
	}
	for _, k := range []uint{9, 15, 16, 30, 31, 32, 48, 62} {
		p := int64(1) << k
		s64Divs = append(s64Divs, p-1, p, p+1, -(p - 1), -p, -(p + 1))
	}
	s64Divs = append(s64Divs, math.MaxInt64, math.MaxInt64-1, math.MinInt64+1)

	var u64Divs []uint64
	for d := uint64(1); d <= 300; d++ {
		u64Divs = append(u64Divs, d)
	}
	for _, k := range []uint{9, 15, 16, 31, 32, 48, 62, 63} {
		p := uint64(1) << k
		u64Divs = append(u64Divs, p-1, p, p+1)
	}
	u64Divs = append(u64Divs, math.MaxUint64-1, math.MaxUint64)

	var s32Divs []int32
	for _, d := range []int32{-300, -257, -256, -255, -17, -8, -7, -4, -3, -2, -1, 1, 2, 3, 4, 5, 7, 8, 9, 10, 17, 100, 255, 256, 257, 300, (1 << 16) - 1, 1 << 16, (1 << 16) + 1, math.MaxInt32 - 1, math.MaxInt32, math.MinInt32 + 1} {
		s32Divs = append(s32Divs, d)
	}
	var u32Divs []uint32
	for _, d := range []uint32{1, 2, 3, 4, 5, 7, 8, 9, 10, 17, 100, 255, 256, 257, 300, (1 << 16) - 1, 1 << 16, (1 << 16) + 1, (1 << 31) - 1, 1 << 31, (1 << 31) + 1, math.MaxUint32 - 1, math.MaxUint32} {
		u32Divs = append(u32Divs, d)
	}

	s64Lit := func(d int64) string {
		if d >= 0 {
			return fmt.Sprintf("i64(%d)", d)
		}
		return fmt.Sprintf("(0 - i64(%d))", uint64(-d))
	}

	// Deterministic edge + 10,000 random values computed identically in Go and Pill.
	const nRand = 10000
	s64Vals := []int64{
		0, 1, -1, 2, -2, 3, -3, 7, -7, 127, -128, 255, -256,
		math.MaxInt32, math.MinInt32, math.MaxInt64, math.MaxInt64 - 1,
		math.MinInt64, math.MinInt64 + 1,
	}
	var rng uint64 = 0x123456789abcdef0
	for i := 0; i < nRand; i++ {
		rng = rng*6364136223846793005 + 1442695040888963407
		s64Vals = append(s64Vals, int64(rng))
	}

	u64Vals := []uint64{
		0, 1, 2, 3, 7, 127, 255, 256,
		math.MaxUint32, uint64(1) << 32, (uint64(1) << 63) - 1, uint64(1) << 63,
		math.MaxUint64 - 1, math.MaxUint64,
	}
	rng = 0xfedcba9876543210
	for i := 0; i < nRand; i++ {
		rng = rng*6364136223846793005 + 1442695040888963407
		u64Vals = append(u64Vals, rng)
	}

	// Verify signed 64-bit divisors (split into chunks of 40 divisors per function to keep compile time low).
	var src strings.Builder
	src.WriteString(`
fn s64_edge(idx: i64) -> i64 {
    if idx == 0 { return 0 }
    if idx == 1 { return 1 }
    if idx == 2 { return -1 }
    if idx == 3 { return 2 }
    if idx == 4 { return -2 }
    if idx == 5 { return 3 }
    if idx == 6 { return -3 }
    if idx == 7 { return 7 }
    if idx == 8 { return -7 }
    if idx == 9 { return 127 }
    if idx == 10 { return -128 }
    if idx == 11 { return 255 }
    if idx == 12 { return -256 }
    if idx == 13 { return 2147483647 }
    if idx == 14 { return -2147483648 }
    if idx == 15 { return 9223372036854775807 }
    if idx == 16 { return 9223372036854775806 }
    if idx == 17 { return i64(0x8000000000000000) }
    return i64(0x8000000000000001)
}
fn u64_edge(idx: i64) -> u64 {
    if idx == 0 { return 0 }
    if idx == 1 { return 1 }
    if idx == 2 { return 2 }
    if idx == 3 { return 3 }
    if idx == 4 { return 7 }
    if idx == 5 { return 127 }
    if idx == 6 { return 255 }
    if idx == 7 { return 256 }
    if idx == 8 { return 0xFFFFFFFF }
    if idx == 9 { return 0x100000000 }
    if idx == 10 { return 0x7FFFFFFFFFFFFFFF }
    if idx == 11 { return 0x8000000000000000 }
    if idx == 12 { return 0xFFFFFFFFFFFFFFFE }
    return 0xFFFFFFFFFFFFFFFF
}
`)

	// Group s64 divisors into functions of 40 each; inside each function, loop over edges + 10,000 LCG values
	// and check against Go's exact XOR checksum!
	const groupSz = 40
	nS64Groups := (len(s64Divs) + groupSz - 1) / groupSz
	for g := 0; g < nS64Groups; g++ {
		lo := g * groupSz
		hi := lo + groupSz
		if hi > len(s64Divs) {
			hi = len(s64Divs)
		}
		var want uint64
		for _, d := range s64Divs[lo:hi] {
			for _, x := range s64Vals {
				if x == math.MinInt64 && d == -1 {
					continue
				}
				q := uint64(x / d)
				r := uint64(x % d)
				want = (want * 131) ^ q ^ (r * 7)
			}
		}
		fmt.Fprintf(&src, "fn chk_s64_%d() -> i32 {\n    var acc: u64 = 0\n", g)
		for _, d := range s64Divs[lo:hi] {
			dl := s64Lit(d)
			fmt.Fprintf(&src, "    var i_%d: i64 = 0\n    while i_%d < 19 {\n", uint64(d), uint64(d))
			fmt.Fprintf(&src, "        let x = s64_edge(i_%d)\n", uint64(d))
			if d == -1 {
				fmt.Fprintf(&src, "        if x != i64(0x8000000000000000) {\n")
				fmt.Fprintf(&src, "            let q = u64(x / %s)\n            let r = u64(x %% %s)\n            acc = (acc * 131) ^ q ^ (r * 7)\n        }\n", dl, dl)
			} else {
				fmt.Fprintf(&src, "        let q = u64(x / %s)\n        let r = u64(x %% %s)\n        acc = (acc * 131) ^ q ^ (r * 7)\n", dl, dl)
			}
			fmt.Fprintf(&src, "        i_%d += 1\n    }\n", uint64(d))
			fmt.Fprintf(&src, "    var r_%d: u64 = 0x123456789abcdef0\n    var k_%d: i64 = 0\n    while k_%d < %d {\n", uint64(d), uint64(d), uint64(d), nRand)
			fmt.Fprintf(&src, "        r_%d = r_%d * 6364136223846793005 + 1442695040888963407\n        let x = i64(r_%d)\n", uint64(d), uint64(d), uint64(d))
			fmt.Fprintf(&src, "        let q = u64(x / %s)\n        let r = u64(x %% %s)\n        acc = (acc * 131) ^ q ^ (r * 7)\n", dl, dl)
			fmt.Fprintf(&src, "        k_%d += 1\n    }\n", uint64(d))
		}
		fmt.Fprintf(&src, "    if acc != 0x%x { return %d }\n    return 0\n}\n", want, g+1)
	}

	nU64Groups := (len(u64Divs) + groupSz - 1) / groupSz
	for g := 0; g < nU64Groups; g++ {
		lo := g * groupSz
		hi := lo + groupSz
		if hi > len(u64Divs) {
			hi = len(u64Divs)
		}
		var want uint64
		for _, d := range u64Divs[lo:hi] {
			for _, x := range u64Vals {
				q := x / d
				r := x % d
				want = (want * 131) ^ q ^ (r * 7)
			}
		}
		fmt.Fprintf(&src, "fn chk_u64_%d() -> i32 {\n    var acc: u64 = 0\n", g)
		for _, d := range u64Divs[lo:hi] {
			fmt.Fprintf(&src, "    var i_%d: i64 = 0\n    while i_%d < 14 {\n", d, d)
			fmt.Fprintf(&src, "        let x = u64_edge(i_%d)\n", d)
			fmt.Fprintf(&src, "        let q = x / u64(%d)\n        let r = x %% u64(%d)\n        acc = (acc * 131) ^ q ^ (r * 7)\n", d, d)
			fmt.Fprintf(&src, "        i_%d += 1\n    }\n", d)
			fmt.Fprintf(&src, "    var r_%d: u64 = 0xfedcba9876543210\n    var k_%d: i64 = 0\n    while k_%d < %d {\n", d, d, d, nRand)
			fmt.Fprintf(&src, "        r_%d = r_%d * 6364136223846793005 + 1442695040888963407\n        let x = r_%d\n", d, d, d)
			fmt.Fprintf(&src, "        let q = x / u64(%d)\n        let r = x %% u64(%d)\n        acc = (acc * 131) ^ q ^ (r * 7)\n", d, d)
			fmt.Fprintf(&src, "        k_%d += 1\n    }\n", d)
		}
		fmt.Fprintf(&src, "    if acc != 0x%x { return %d }\n    return 0\n}\n", want, 100+g+1)
	}

	// 32-bit signed and unsigned tests (including dirty upper 32 bits from wrapping arithmetic!)
	var wantS32 uint64
	rng = 0x55aa55aa11223344
	s32Vals := []int32{0, 1, -1, 2, -2, 7, -7, 127, -128, math.MaxInt32, math.MaxInt32 - 1, math.MinInt32, math.MinInt32 + 1}
	for i := 0; i < nRand; i++ {
		rng = rng*6364136223846793005 + 1442695040888963407
		s32Vals = append(s32Vals, int32(rng>>16))
	}
	for _, d := range s32Divs {
		for _, x := range s32Vals {
			if x == math.MinInt32 && d == -1 {
				continue
			}
			q := uint64(uint32(x / d))
			r := uint64(uint32(x % d))
			wantS32 = (wantS32 * 131) ^ q ^ (r * 7)
		}
	}
	src.WriteString(`fn s32_edge(idx: i64) -> i32 {
    if idx == 0 { return 0 }
    if idx == 1 { return 1 }
    if idx == 2 { return -1 }
    if idx == 3 { return 2 }
    if idx == 4 { return -2 }
    if idx == 5 { return 7 }
    if idx == 6 { return -7 }
    if idx == 7 { return 127 }
    if idx == 8 { return -128 }
    if idx == 9 { return 2147483647 }
    if idx == 10 { return 2147483646 }
    if idx == 11 { return i32(0x80000000) }
    return i32(0x80000001)
}
fn chk_s32() -> i32 {
    var acc: u64 = 0
`)
	for _, d := range s32Divs {
		dl := fmt.Sprintf("i32(%d)", d)
		if d < 0 {
			dl = fmt.Sprintf("(i32(0) - i32(%d))", int64(-int64(d)))
		}
		fmt.Fprintf(&src, "    var i_%d: i64 = 0\n    while i_%d < 13 {\n        let x = s32_edge(i_%d)\n", uint32(d), uint32(d), uint32(d))
		if d == -1 {
			fmt.Fprintf(&src, "        if x != i32(0x80000000) {\n            let q = u64(u32(x / %s))\n            let r = u64(u32(x %% %s))\n            acc = (acc * 131) ^ q ^ (r * 7)\n        }\n", dl, dl)
		} else {
			fmt.Fprintf(&src, "        let q = u64(u32(x / %s))\n        let r = u64(u32(x %% %s))\n        acc = (acc * 131) ^ q ^ (r * 7)\n", dl, dl)
		}
		fmt.Fprintf(&src, "        i_%d += 1\n    }\n", uint32(d))
		fmt.Fprintf(&src, "    var r_%d: u64 = 0x55aa55aa11223344\n    var k_%d: i64 = 0\n    while k_%d < %d {\n", uint32(d), uint32(d), uint32(d), nRand)
		fmt.Fprintf(&src, "        r_%d = r_%d * 6364136223846793005 + 1442695040888963407\n        let x = i32(r_%d >> 16)\n", uint32(d), uint32(d), uint32(d))
		fmt.Fprintf(&src, "        let q = u64(u32(x / %s))\n        let r = u64(u32(x %% %s))\n        acc = (acc * 131) ^ q ^ (r * 7)\n", dl, dl)
		fmt.Fprintf(&src, "        k_%d += 1\n    }\n", uint32(d))
	}
	fmt.Fprintf(&src, "    if acc != 0x%x { return 180 }\n    return 0\n}\n", wantS32)

	var wantU32 uint64
	rng = 0xaabbccdd99887766
	u32Vals := []uint32{0, 1, 2, 3, 7, 255, 65535, 1 << 31, math.MaxUint32 - 1, math.MaxUint32}
	for i := 0; i < nRand; i++ {
		rng = rng*6364136223846793005 + 1442695040888963407
		u32Vals = append(u32Vals, uint32(rng>>16))
	}
	for _, d := range u32Divs {
		for _, x := range u32Vals {
			q := uint64(x / d)
			r := uint64(x % d)
			wantU32 = (wantU32 * 131) ^ q ^ (r * 7)
		}
	}
	src.WriteString(`fn u32_edge(idx: i64) -> u32 {
    if idx == 0 { return 0 }
    if idx == 1 { return 1 }
    if idx == 2 { return 2 }
    if idx == 3 { return 3 }
    if idx == 4 { return 7 }
    if idx == 5 { return 255 }
    if idx == 6 { return 65535 }
    if idx == 7 { return 0x80000000 }
    if idx == 8 { return 0xFFFFFFFE }
    return 0xFFFFFFFF
}
fn chk_u32() -> i32 {
    var acc: u64 = 0
`)
	for _, d := range u32Divs {
		fmt.Fprintf(&src, "    var i_%d: i64 = 0\n    while i_%d < 10 {\n        let x = u32_edge(i_%d)\n", d, d, d)
		fmt.Fprintf(&src, "        let q = u64(x / u32(%d))\n        let r = u64(x %% u32(%d))\n        acc = (acc * 131) ^ q ^ (r * 7)\n        i_%d += 1\n    }\n", d, d, d)
		fmt.Fprintf(&src, "    var r_%d: u64 = 0xaabbccdd99887766\n    var k_%d: i64 = 0\n    while k_%d < %d {\n", d, d, d, nRand)
		fmt.Fprintf(&src, "        r_%d = r_%d * 6364136223846793005 + 1442695040888963407\n        let x = u32(r_%d >> 16)\n", d, d, d)
		fmt.Fprintf(&src, "        let q = u64(x / u32(%d))\n        let r = u64(x %% u32(%d))\n        acc = (acc * 131) ^ q ^ (r * 7)\n        k_%d += 1\n    }\n", d, d, d)
	}
	fmt.Fprintf(&src, "    if acc != 0x%x { return 190 }\n    return 0\n}\n", wantU32)

	src.WriteString("fn main() -> i32 {\n")
	for g := 0; g < nS64Groups; g++ {
		fmt.Fprintf(&src, "    let rs%d = chk_s64_%d()\n    if rs%d != 0 { return rs%d }\n", g, g, g, g)
	}
	for g := 0; g < nU64Groups; g++ {
		fmt.Fprintf(&src, "    let ru%d = chk_u64_%d()\n    if ru%d != 0 { return ru%d }\n", g, g, g, g)
	}
	src.WriteString("    let r32s = chk_s32()\n    if r32s != 0 { return r32s }\n")
	src.WriteString("    let r32u = chk_u32()\n    if r32u != 0 { return r32u }\n")
	src.WriteString("    return 0\n}\n")

	pillPath := filepath.Join(dir, "div_all.pill")
	if err := os.WriteFile(pillPath, []byte(src.String()), 0644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "div_all.exe")
	if out, err := exec.Command(pillc, "build", pillPath, "-o", exe).CombinedOutput(); err != nil {
		t.Fatalf("build div_all.pill failed: %v\n%s", err, string(out))
	}
	if rc := runExeExit(t, exe); rc != 0 {
		t.Fatalf("div_all failed with exit %d", rc)
	}
}

// TestStage1RotatesAndBitops checks 64-bit/32-bit constant & variable rotates,
// test-imm branches, and std.core.math popcnt/lzcnt/tzcnt on both MIR and --ast.
func TestStage1RotatesAndBitops(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	var wantBitops uint64
	testVals := []uint64{0, 1, 2, 3, 0x8000000000000000, 0xFFFFFFFFFFFFFFFF, 0x0123456789ABCDEF, 0x0000F00000000000}
	for _, v := range testVals {
		p := uint64(bits.OnesCount64(v))
		l := uint64(bits.LeadingZeros64(v))
		tz := uint64(bits.TrailingZeros64(v))
		wantBitops = (wantBitops * 131) ^ (p + l*100 + tz*10000)
	}

	var wantRot64 uint64
	var x64 uint64 = 0x0123456789ABCDEF
	for k := uint(0); k < 64; k++ {
		wantRot64 ^= bits.RotateLeft64(x64, int(k))
		wantRot64 ^= bits.RotateLeft64(x64, -int(k)) * 3
	}
	var wantRot32 uint32
	var x32 uint32 = 0x89ABCDEF
	for k := uint(0); k < 32; k++ {
		wantRot32 ^= bits.RotateLeft32(x32, int(k))
		wantRot32 ^= bits.RotateLeft32(x32, -int(k)) * 3
	}

	src := fmt.Sprintf(`import std.core.math { * }

fn rotl64_v(x: u64, k: u64) -> u64 { return (x << k) | (x >> (64 - k)) }
fn rotr64_v(x: u64, k: u64) -> u64 { return (x >> k) | (x << (64 - k)) }
fn rotl32_v(x: u32, k: u32) -> u32 { return (x << k) | (x >> (32 - k)) }
fn rotr32_v(x: u32, k: u32) -> u32 { return (x >> k) | (x << (32 - k)) }

fn test_mask_branch(x: i64) -> i64 {
    var s: i64 = 0
    if (x & 1) == 0 { s += 1 } else { s += 2 }
    if (x & 0xF0) != 0 { s += 4 } else { s += 8 }
    if (0x100 & x) == 0 { s += 16 }
    return s
}

fn main() -> i32 {
    // 1. Variable & constant 64-bit rotates (including k == 0)
    let x64: u64 = 0x0123456789ABCDEF
    var r64: u64 = 0
    var k: u64 = 0
    while k < 64 {
        r64 = r64 ^ rotl64_v(x64, k)
        r64 = r64 ^ (rotr64_v(x64, k) * 3)
        k += 1
    }
    if r64 != 0x%x { return 1 }

    // Constant 64-bit rotate via OR and XOR
    if ((x64 << 13) | (x64 >> 51)) != rotl64_v(x64, 13) { return 2 }
    if ((x64 << 13) ^ (x64 >> 51)) != rotl64_v(x64, 13) { return 3 }

    // 2. Variable & constant 32-bit rotates (including k == 0)
    let x32: u32 = 0x89ABCDEF
    var r32: u32 = 0
    var k32: u32 = 0
    while k32 < 32 {
        r32 = r32 ^ rotl32_v(x32, k32)
        r32 = r32 ^ (rotr32_v(x32, k32) * 3)
        k32 += 1
    }
    if u32(r32) != 0x%x { return 4 }

    // 3. popcnt, lzcnt, tzcnt via std.core.math
    var acc: u64 = 0
    var vals: u64 = 0
    var idx: i64 = 0
    while idx < 8 {
        if idx == 0 { vals = 0 }
        else if idx == 1 { vals = 1 }
        else if idx == 2 { vals = 2 }
        else if idx == 3 { vals = 3 }
        else if idx == 4 { vals = 0x8000000000000000 }
        else if idx == 5 { vals = 0xFFFFFFFFFFFFFFFF }
        else if idx == 6 { vals = 0x0123456789ABCDEF }
        else { vals = 0x0000F00000000000 }
        acc = (acc * 131) ^ (popcnt(vals) + lzcnt(vals) * 100 + tzcnt(vals) * 10000)
        idx += 1
    }
    if acc != 0x%x { return 5 }

    // 4. test reg, imm branches
    if test_mask_branch(0) != 25 { return 6 }
    if test_mask_branch(1) != 26 { return 7 }
    if test_mask_branch(0x111) != 6 { return 8 }

    return 0
}
`, wantRot64, wantRot32, wantBitops)

	pillPath := filepath.Join(dir, "rot_bitops.pill")
	if err := os.WriteFile(pillPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	repoRoot, _ := filepath.Abs("..")
	for _, backend := range []struct {
		name string
		args []string
	}{
		{"mir", []string{"build", pillPath, "-o"}},
		{"ast", []string{"build", "--ast", pillPath, "-o"}},
		{"mir_norot", []string{"build", "--no-pass=rotate", pillPath, "-o"}},
	} {
		exe := filepath.Join(dir, "rot_bitops_"+backend.name+".exe")
		cmd := exec.Command(pillc, append(backend.args, exe)...)
		cmd.Dir = repoRoot
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s build failed: %v\n%s", backend.name, err, string(out))
		}
		if rc := runExeExit(t, exe); rc != 0 {
			t.Fatalf("%s rot_bitops failed with exit %d", backend.name, rc)
		}
	}
}
