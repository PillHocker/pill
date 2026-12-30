package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func hasLinuxWSL(t *testing.T) bool {
	t.Helper()
	cmd := exec.Command("wsl.exe", "-d", "Ubuntu", "--", "true")
	return cmd.Run() == nil
}

func runPillOnWinAndLinux(t *testing.T, pillc, dir, name, allocHeaderWin, allocHeaderLinux, body string, wantExit int, checkLinuxObjdump func(t *testing.T, disasm string)) {
	t.Helper()
	winSrcPath := filepath.Join(dir, name+"_win.pill")
	if err := os.WriteFile(winSrcPath, []byte(allocHeaderWin+body), 0644); err != nil {
		t.Fatal(err)
	}
	winExe := filepath.Join(dir, name+".exe")
	out, err := exec.Command(pillc, "build", winSrcPath, "-o", winExe).CombinedOutput()
	if err != nil {
		t.Fatalf("%s win build failed: %v\n%s", name, err, out)
	}
	runWin := exec.Command(winExe)
	runWinOut, err := runWin.CombinedOutput()
	winCode := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			winCode = ee.ExitCode()
		} else {
			t.Fatalf("%s win run failed: %v\n%s", name, err, runWinOut)
		}
	}
	if winCode != wantExit {
		t.Fatalf("%s win exit = %d, want %d\n%s", name, winCode, wantExit, runWinOut)
	}

	if !hasLinuxWSL(t) {
		t.Logf("skipping Linux run for %s (WSL Ubuntu unavailable)", name)
		return
	}
	linSrcPath := filepath.Join(dir, name+"_lin.pill")
	if err := os.WriteFile(linSrcPath, []byte(allocHeaderLinux+body), 0644); err != nil {
		t.Fatal(err)
	}
	elfPath := filepath.Join(dir, name)
	out, err = exec.Command(pillc, "build", "--target", "linux", linSrcPath, "-o", elfPath).CombinedOutput()
	if err != nil {
		t.Fatalf("%s linux build failed: %v\n%s", name, err, out)
	}
	wslElfBytes, err := exec.Command("wsl.exe", "-d", "Ubuntu", "--", "wslpath", "-a", strings.ReplaceAll(elfPath, "\\", "/")).Output()
	if err != nil {
		t.Fatalf("%s wslpath failed: %v", name, err)
	}
	wslElf := strings.TrimSpace(string(wslElfBytes))
	script := "f=$(mktemp)\ncp '" + wslElf + "' \"$f\"\nchmod +x \"$f\"\nset +e\n\"$f\"\nrc=$?\nrm -f \"$f\"\necho \"EXIT:$rc\"\n"
	linCmd := exec.Command("wsl.exe", "-d", "Ubuntu", "--", "bash", "-s")
	linCmd.Stdin = strings.NewReader(script)
	linOut, err := linCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s linux run failed: %v\n%s", name, err, linOut)
	}
	sOut := strings.TrimSpace(string(linOut))
	wantTag := "EXIT:" + itoa(wantExit)
	if !strings.HasSuffix(sOut, wantTag) {
		t.Fatalf("%s linux output = %q, want suffix %q", name, sOut, wantTag)
	}
	if checkLinuxObjdump != nil {
		data, err := os.ReadFile(elfPath)
		if err != nil {
			t.Fatal(err)
		}
		ePhoff := binary.LittleEndian.Uint64(data[32:40])
		ePhentsize := int(binary.LittleEndian.Uint16(data[54:56]))
		ePhnum := int(binary.LittleEndian.Uint16(data[56:58]))
		var pOff, pSz uint64
		for i := 0; i < ePhnum; i++ {
			off := int(ePhoff) + i*ePhentsize
			pType := binary.LittleEndian.Uint32(data[off : off+4])
			pFlags := binary.LittleEndian.Uint32(data[off+4 : off+8])
			if pType == 1 && (pFlags&1) != 0 {
				pOff = binary.LittleEndian.Uint64(data[off+8 : off+16])
				pSz = binary.LittleEndian.Uint64(data[off+32 : off+40])
				break
			}
		}
		if pSz == 0 {
			t.Fatalf("%s: could not locate executable PT_LOAD", name)
		}
		disOut, err := exec.Command("wsl.exe", "-d", "Ubuntu", "--", "objdump", "-D", "-b", "binary", "-m", "i386:x86-64",
			"--start-address="+u64oa(pOff), "--stop-address="+u64oa(pOff+pSz), wslElf).CombinedOutput()
		if err != nil {
			t.Fatalf("%s objdump failed: %v\n%s", name, err, disOut)
		}
		checkLinuxObjdump(t, string(disOut))
	}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [24]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func u64oa(v uint64) string {
	if v == 0 {
		return "0"
	}
	var buf [24]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// Verifies Phase 3 range/bitmask branch compression, known-bits mask/cast/store cleanup,
// val_zext_sz shift-cast elision, TID_BOOL/sign-extension safety, and 2-way eq guard.
func TestPhase3BranchBitmaskAndZext(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	allocWin := `
extern "C" fn VirtualAlloc(addr: u64, size: usize, fl: u32, prot: u32) -> *mut u8
fn test_alloc(n: usize) -> *mut u8 {
	unsafe { return VirtualAlloc(0, n, 12288, 4) }
}
`
	allocLin := `
extern "C" fn mmap(addr: i64, len: u64, prot: i32, flags: i32, fd: i32, off: i64) -> *mut u8
fn test_alloc(n: usize) -> *mut u8 {
	unsafe { return mmap(0, u64(n), 3, 34, -1, 0) }
}
`
	src := `
fn in_signed_range(x: i64) -> i64 {
	if x >= -10 and x <= 10 { return 1 }
	return 0
}

fn out_signed_range(x: i64) -> i64 {
	if x < -10 or x > 10 { return 1 }
	return 0
}

fn in_u64_top_range(x: u64) -> i64 {
	if x >= 0xFFFFFFFFFFFFFFF0 and x <= 0xFFFFFFFFFFFFFFFF { return 1 }
	return 0
}

fn is_ws(c: u8) -> i64 {
	if c == 32 or c == 9 or c == 10 or c == 13 { return 1 }
	return 0
}

fn is_ident_start(c: u8) -> i64 {
	if (c >= 97 and c <= 122) or (c >= 65 and c <= 90) or c == 95 { return 1 }
	return 0
}

fn is_ident_body(c: u8) -> i64 {
	if (c >= 97 and c <= 122) or (c >= 65 and c <= 90) or (c >= 48 and c <= 57) or c == 95 { return 1 }
	return 0
}

fn is_span63(x: u64) -> i64 {
	if x == 100 or x == 120 or x == 140 or x == 163 { return 1 }
	return 0
}

fn is_neg_set(x: i64) -> i64 {
	if x == -30 or x == -10 or x == 0 or x == 15 or x == 32 { return 1 }
	return 0
}

fn two_way_eq(c: u8) -> i64 {
	if c == 10 or c == 13 { return 1 }
	return 0
}

fn count_digits(s: [u8]) -> i64 {
	var i: usize = 0
	var n: i64 = 0
	while i < s.len {
		if s[i] >= 48 and s[i] <= 57 { n += 1 }
		i += 1
	}
	return n
}

fn pack_and_unpack(a: u8, b: u8, c: u8, d: u8, out: *mut u8) -> u32 {
	let v: u32 = (u32(a) << 18) | (u32(b) << 12) | (u32(c) << 6) | u32(d)
	unsafe {
		out[0] = u8((v >> 16) & 255)
		out[1] = u8((v >> 8) & 255)
		out[2] = u8(v & 255)
	}
	return v
}

fn sign_ext_i8(x: i8) -> u32 {
	return u32(x)
}

fn store_bool_from_int(x: i64, out: *mut u8) {
	let b: bool = x != 0
	unsafe {
		out[0] = u8(b)
	}
}

fn main() -> i32 {
	let i64_min: i64 = -9223372036854775807 - 1
	let i64_max: i64 = 9223372036854775807
	if in_signed_range(i64_min) != 0 { return 1 }
	if in_signed_range(i64_min + 1) != 0 { return 2 }
	if in_signed_range(-128) != 0 { return 3 }
	if in_signed_range(-11) != 0 { return 4 }
	if in_signed_range(-10) != 1 { return 5 }
	if in_signed_range(0) != 1 { return 6 }
	if in_signed_range(10) != 1 { return 7 }
	if in_signed_range(11) != 0 { return 8 }
	if in_signed_range(127) != 0 { return 9 }
	if in_signed_range(i64_max) != 0 { return 10 }
	if out_signed_range(-10) != 0 { return 11 }
	if out_signed_range(10) != 0 { return 12 }
	if out_signed_range(-11) != 1 { return 13 }
	if out_signed_range(11) != 1 { return 14 }
	if out_signed_range(i64_min) != 1 { return 15 }
	if out_signed_range(i64_max) != 1 { return 16 }

	if in_u64_top_range(0) != 0 { return 17 }
	if in_u64_top_range(0xFFFFFFFFFFFFFFEF) != 0 { return 18 }
	if in_u64_top_range(0xFFFFFFFFFFFFFFF0) != 1 { return 19 }
	if in_u64_top_range(0xFFFFFFFFFFFFFFFF) != 1 { return 20 }

	var c: i64 = 0
	var ws_cnt: i64 = 0
	var is_cnt: i64 = 0
	var ib_cnt: i64 = 0
	var tw_cnt: i64 = 0
	while c < 256 {
		let b = u8(c)
		if is_ws(b) == 1 { ws_cnt += 1 }
		if is_ident_start(b) == 1 { is_cnt += 1 }
		if is_ident_body(b) == 1 { ib_cnt += 1 }
		if two_way_eq(b) == 1 { tw_cnt += 1 }
		c += 1
	}
	if ws_cnt != 4 { return 21 }
	if is_cnt != 53 { return 22 }
	if ib_cnt != 63 { return 23 }
	if tw_cnt != 2 { return 24 }

	if is_span63(99) != 0 { return 25 }
	if is_span63(100) != 1 { return 26 }
	if is_span63(120) != 1 { return 27 }
	if is_span63(121) != 0 { return 28 }
	if is_span63(140) != 1 { return 29 }
	if is_span63(163) != 1 { return 30 }
	if is_span63(164) != 0 { return 31 }
	if is_span63(0xFFFFFFFFFFFFFFFF) != 0 { return 32 }

	if is_neg_set(-1000) != 0 { return 33 }
	if is_neg_set(-31) != 0 { return 34 }
	if is_neg_set(-30) != 1 { return 35 }
	if is_neg_set(-10) != 1 { return 36 }
	if is_neg_set(0) != 1 { return 37 }
	if is_neg_set(15) != 1 { return 38 }
	if is_neg_set(32) != 1 { return 39 }
	if is_neg_set(33) != 0 { return 40 }
	if is_neg_set(i64_min) != 0 { return 41 }
	if is_neg_set(i64_max) != 0 { return 42 }

	if count_digits("a0b12c9/0:z") != 5 { return 43 }

	let p = test_alloc(64)
	let packed = pack_and_unpack(0x12, 0x34, 0x15, 0x3F, p)
	let want_p: u32 = (u32(0x12) << 18) | (u32(0x34) << 12) | (u32(0x15) << 6) | u32(0x3F)
	if packed != want_p { return 44 }
	unsafe {
		if p[0] != u8((want_p >> 16) & 255) { return 45 }
		if p[1] != u8((want_p >> 8) & 255) { return 46 }
		if p[2] != u8(want_p & 255) { return 47 }
	}
	if sign_ext_i8(-5) != 0xFFFFFFFB { return 48 }
	store_bool_from_int(5, p)
	unsafe { if p[0] != 1 { return 49 } }
	store_bool_from_int(0, p)
	unsafe { if p[0] != 0 { return 50 } }
	return 0
}
`
	srcPath := filepath.Join(dir, "p3_bm.pill")
	if err := os.WriteFile(srcPath, []byte(allocWin+src), 0644); err != nil {
		t.Fatal(err)
	}
	mirOut, err := exec.Command(pillc, "mir", srcPath).CombinedOutput()
	if err != nil {
		t.Fatalf("mir failed: %v\n%s", err, mirOut)
	}
	mir := string(mirOut)
	if !strings.Contains(mir, "shr ") {
		t.Fatalf("expected bitmask shr in MIR:\n%s", mir)
	}
	// 2-way eq guard: two_way_eq must not be converted into a bitmask shift.
	twStart := strings.Index(mir, "fn @two_way_eq")
	if twStart < 0 {
		t.Fatalf("missing fn @two_way_eq in MIR")
	}
	twBody := mir[twStart:]
	if next := strings.Index(twBody[1:], "fn @"); next >= 0 {
		twBody = twBody[:next+1]
	}
	if strings.Contains(twBody, "shr ") {
		t.Fatalf("2-way eq unexpectedly converted to bitmask:\n%s", twBody)
	}
	// Narrow-store cast cleanup in pack_and_unpack: redundant `& 255` must be gone.
	puStart := strings.Index(mir, "fn @pack_and_unpack")
	if puStart < 0 {
		t.Fatalf("missing fn @pack_and_unpack in MIR")
	}
	puBody := mir[puStart:]
	if next := strings.Index(puBody[1:], "fn @"); next >= 0 {
		puBody = puBody[:next+1]
	}
	if strings.Contains(puBody, "const 255") {
		t.Fatalf("expected redundant & 255 removed in pack_and_unpack MIR:\n%s", puBody)
	}

	runPillOnWinAndLinux(t, pillc, dir, "p3_bm_run", allocWin, allocLin, src, 0, func(t *testing.T, disasm string) {
		if !strings.Contains(disasm, "\tbt ") {
			t.Fatalf("expected x86 bt instruction in Linux disassembly")
		}
		if strings.Contains(disasm, "and    $0xff,") {
			t.Fatalf("unexpected redundant and $0xff in Linux disassembly")
		}
	})

	// Also verify bool(non_zero_int) stays normalized to 1 (never leaks raw 5).
	statsOut, err := exec.Command(pillc, "mir-stats", srcPath).CombinedOutput()
	if err != nil || !bytes.Contains(statsOut, []byte("mir_verify_errors: 0")) {
		t.Fatalf("mir-stats failed or verify error: %v\n%s", err, statsOut)
	}
}

// Verifies Phase 3 BMI1 lowering (blsi, blsr, andn), test r,r, SIB lea address reuse
// across scales 2/4/8 + non-zero disp, high registers r8..r15, and dead call-return spills.
func TestPhase3BMI1AndSibLea(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	allocWin := `
extern "C" fn VirtualAlloc(addr: u64, size: usize, fl: u32, prot: u32) -> *mut u8
fn test_alloc(n: usize) -> *mut u8 {
	unsafe { return VirtualAlloc(0, n, 12288, 4) }
}
`
	allocLin := `
extern "C" fn mmap(addr: i64, len: u64, prot: i32, flags: i32, fd: i32, off: i64) -> *mut u8
fn test_alloc(n: usize) -> *mut u8 {
	unsafe { return mmap(0, u64(n), 3, 34, -1, 0) }
}
`
	src := `
struct Pair {
	pad: i64,
	val: i64,
}

fn bit_enum_sum(mask0: u64, forbid: u64, universe: u64) -> u64 {
	var m = (mask0 & (forbid ^ 0xFFFFFFFFFFFFFFFF)) & universe
	var sum: u64 = 0
	var cnt: u64 = 0
	while m != 0 {
		let b = m & (0 - m)
		m = m ^ b
		sum += b
		cnt += 1
	}
	return sum ^ (cnt << 3)
}

fn pop_blsr(x0: u64) -> u64 {
	var x = x0
	var c: u64 = 0
	while x != 0 {
		x = x & (x - 1)
		c += 1
	}
	return c
}

fn high_reg_bmi(a: u64, b: u64, c: u64, d: u64, e: u64, f: u64, g: u64) -> u64 {
	let n1 = (a ^ 0xFFFFFFFFFFFFFFFF) & b
	let n2 = (c ^ 0xFFFFFFFFFFFFFFFF) & d
	let n3 = (e ^ 0xFFFFFFFFFFFFFFFF) & f
	let l1 = g & (0 - g)
	let r1 = g & (g - 1)
	return (n1 ^ n2 ^ n3) + l1 + r1
}

fn swap_i16(a: *mut i16, i: i64, j: i64) {
	unsafe {
		let t = a[i]
		a[i] = a[j]
		a[j] = t
	}
}

fn swap_i32(a: *mut i32, i: i64, j: i64) {
	unsafe {
		let t = a[i]
		a[i] = a[j]
		a[j] = t
	}
}

fn swap_i64(a: *mut i64, i: i64, j: i64) {
	unsafe {
		let t = a[i]
		a[i] = a[j]
		a[j] = t
	}
}

fn swap_pair_val(a: *mut Pair, i: i64, j: i64) {
	unsafe {
		let t = a[i].val
		a[i].val = a[j].val
		a[j].val = t
	}
}

fn rec_discard(a: *mut i64, lo: i64, hi: i64) -> i64 {
	if lo >= hi { return lo }
	let mid = (lo + hi) / 2
	unsafe {
		let t = a[lo]
		a[lo] = a[hi]
		a[hi] = t
	}
	rec_discard(a, lo, mid)
	rec_discard(a, mid + 1, hi)
	return hi - lo
}

fn main() -> i32 {
	let hi_bit: u64 = 0x8000000000000000
	if bit_enum_sum(0, 0, 0xFFFFFFFFFFFFFFFF) != 0 { return 1 }
	if bit_enum_sum(1, 0, 0xFFFFFFFFFFFFFFFF) != (1 ^ 8) { return 2 }
	if bit_enum_sum(hi_bit, 0, 0xFFFFFFFFFFFFFFFF) != (hi_bit ^ 8) { return 3 }
	if bit_enum_sum(0x55, 0x05, 0xFF) != (0x50 ^ 16) { return 4 }

	if pop_blsr(0) != 0 { return 5 }
	if pop_blsr(1) != 1 { return 6 }
	if pop_blsr(hi_bit) != 1 { return 7 }
	if pop_blsr(0xFFFFFFFFFFFFFFFF) != 64 { return 8 }
	if pop_blsr(0x5555555555555555) != 32 { return 9 }

	let hr = high_reg_bmi(0x0F, 0xFF, 0xAA, 0xFF, 0x00, 0x1234, 0x18)
	let want_hr: u64 = ((0xF0 ^ 0x55) ^ 0x1234) + 0x08 + 0x10
	if hr != want_hr { return 10 }

	unsafe {
		let a16 = test_alloc(64) as *mut i16
		a16[0] = 10
		a16[1] = 20
		a16[2] = 30
		a16[3] = 40
		swap_i16(a16, 1, 3)
		if a16[1] != 40 or a16[3] != 20 { return 11 }

		let a32 = test_alloc(64) as *mut i32
		a32[0] = 100
		a32[1] = 200
		a32[2] = 300
		a32[3] = 400
		swap_i32(a32, 0, 2)
		if a32[0] != 300 or a32[2] != 100 { return 12 }

		let a64 = test_alloc(64) as *mut i64
		a64[0] = 1
		a64[1] = 2
		a64[2] = 3
		a64[3] = 4
		swap_i64(a64, 1, 2)
		if a64[1] != 3 or a64[2] != 2 { return 13 }

		let ps = test_alloc(128) as *mut Pair
		ps[0] = Pair { pad: 7, val: 11 }
		ps[1] = Pair { pad: 8, val: 22 }
		ps[2] = Pair { pad: 9, val: 33 }
		swap_pair_val(ps, 0, 2)
		if ps[0].val != 33 or ps[2].val != 11 or ps[0].pad != 7 { return 14 }

		rec_discard(a64, 0, 3)
		if a64[0] + a64[1] + a64[2] + a64[3] != 10 { return 15 }
	}
	return 0
}
`
	runPillOnWinAndLinux(t, pillc, dir, "p3_bmi_lea", allocWin, allocLin, src, 0, func(t *testing.T, disasm string) {
		for _, want := range []string{"blsi ", "blsr ", "andn ", "lea    "} {
			if !strings.Contains(disasm, want) {
				t.Fatalf("expected %q in Linux disassembly", want)
			}
		}
		if !strings.Contains(disasm, ",8)") && !strings.Contains(disasm, ",4)") && !strings.Contains(disasm, ",2)") {
			t.Fatalf("expected scaled SIB lea in Linux disassembly")
		}
	})
}
