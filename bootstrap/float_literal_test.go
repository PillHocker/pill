package main

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func runExeExit(t *testing.T, exe string) int {
	t.Helper()
	err := exec.Command(exe).Run()
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode()
	}
	t.Fatalf("failed to run %s: %v", exe, err)
	return -1
}

// TestFloatLiteralsExact1000 checks 1,000+ float literals (normal, subnormal,
// halfway ties, exponents, very long decimals, overflow, underflow) bit-for-bit
// against Go's strconv.ParseFloat in both f64 and f32 widths on MIR and --ast.
func TestFloatLiteralsExact1000(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	lits := []string{
		"0.0",
		"0.000000000000000000000000",
		"0e0",
		"0e999999",
		"0.0e-999999",
		"1.0",
		"0.5",
		"0.1",
		"0.2",
		"0.3",
		"0.0075",
		"1e-9",
		"1E-9",
		"1e+9",
		"1_000.000_5e-2",
		"3.14159265358979323846264338327950288",
		// f64 boundaries, subnormals, ties-to-even
		"1.7976931348623157e308",
		"1.7976931348623158e308",
		"1.7976931348623159e308",
		"1e309",
		"1e999999",
		"2.2250738585072014e-308",
		"2.225073858507201e-308",
		"2.2250738585072009e-308",
		"5e-324",
		"4.9406564584124654e-324",
		"2.4703282292062327e-324",
		"2.4703282292062328e-324",
		"1e-325",
		"1e-999999",
		// Exact f64 halfway ties: 1 + 2^-53 (tie to even -> 1.0) and 1 + 3*2^-53 (tie to even -> 1 + 2^-51)
		"1.00000000000000011102230246251565404236316680908203125",
		"1.00000000000000011102230246251565404236316680908203125000000001",
		"1.00000000000000033306690738754696212708950042724609375",
		// f32 boundaries, subnormals, double-rounding witnesses
		"3.4028234663852886e38",
		"3.4028235677973366e38",
		"1.1754943508222875e-38",
		"1.1754942106924411e-38",
		"1.401298464324817e-45",
		"7.006492321624085e-46",
		"7.006492321624086e-46",
		// Double rounding witness: strictly > 1 + 2^-24, rounds to 1 + 2^-24 in f64 (tie to even -> 1.0 in f32 if double rounded!),
		// but direct decimal->f32 MUST round UP to 1 + 2^-23.
		"1.0000000596046447753906250000000000000001",
		// Exact f32 halfway tie: 1 + 2^-24 -> tie to even (1.0)
		"1.000000059604644775390625",
		// 800-digit literal to exercise sticky truncation
		"1." + strings.Repeat("0", 790) + "1",
		"0." + strings.Repeat("0", 323) + "247032822920623272088284396434110686182529901307162382212792841250337753635104375932649918180817996189898282347722858865463328355177969898199387398005390939063150356595155702263922908583924491051844359318028499365361525003193704576782492193656236698636584807570015857692699037063119282795585513329278343384093519780155312465972635795746227664652728272200563740064854999770965994704540208281662262378573934507363390079677619305775067401763246736009689513405355374585166611342237666786041621596804619144672918403005300575308490487653917113865916462395249126236538818796362393732804238910186723484976682350898633885879256283027559956575244555072551893136908362547791869486679949683240497058210285131854513962138377228261454376934125320985913276672363281251",
	}

	rng := rand.New(rand.NewSource(20261225))
	for len(lits) < 1050 {
		nd := rng.Intn(22) + 1
		if rng.Intn(15) == 0 {
			nd = rng.Intn(40) + 18
		}
		var sb strings.Builder
		sb.WriteByte(byte('1' + rng.Intn(9)))
		for j := 1; j < nd; j++ {
			sb.WriteByte(byte('0' + rng.Intn(10)))
		}
		digits := sb.String()
		mode := rng.Intn(5)
		var lit string
		switch mode {
		case 0: // plain decimal
			dot := rng.Intn(nd)
			if dot == 0 {
				lit = "0." + strings.Repeat("0", rng.Intn(5)) + digits
			} else {
				lit = digits[:dot] + "." + digits[dot:]
			}
		case 1: // scientific notation across full f64 range
			exp := rng.Intn(650) - 330
			lit = digits[:1] + "." + digits[1:] + fmt.Sprintf("e%d", exp)
			if len(digits) == 1 {
				lit = digits + fmt.Sprintf("e%d", exp)
			}
		case 2: // scientific notation across f32 range (tests f32 normal & subnormal heavily)
			exp := rng.Intn(95) - 48
			eChar := "e"
			if rng.Intn(2) == 0 {
				eChar = "E+"
				if exp < 0 {
					eChar = "E"
				}
			}
			if len(digits) == 1 {
				lit = fmt.Sprintf("%s%s%d", digits, eChar, exp)
			} else {
				lit = fmt.Sprintf("%s.%s%s%d", digits[:1], digits[1:], eChar, exp)
			}
		case 3: // near f64 subnormal boundary
			exp := rng.Intn(25) - 326
			lit = fmt.Sprintf("%s.%se%d", digits[:1], digits[1:], exp)
			if len(digits) == 1 {
				lit = fmt.Sprintf("%se%d", digits, exp)
			}
		default: // integer-like with exponent or small decimal
			exp := rng.Intn(40) - 20
			lit = fmt.Sprintf("%se%d", digits, exp)
		}
		lits = append(lits, lit)
	}

	const chunkSize = 50
	var src strings.Builder
	numChunks := (len(lits) + chunkSize - 1) / chunkSize
	for c := 0; c < numChunks; c++ {
		lo := c * chunkSize
		hi := lo + chunkSize
		if hi > len(lits) {
			hi = len(lits)
		}
		fmt.Fprintf(&src, "fn check_%d() -> i32 {\n", c)
		for i := lo; i < hi; i++ {
			lit := lits[i]
			clean := strings.ReplaceAll(lit, "_", "")
			v64, err64 := strconv.ParseFloat(clean, 64)
			if err64 != nil && !math.IsInf(v64, 0) {
				t.Fatalf("strconv.ParseFloat64(%q): %v", clean, err64)
			}
			want64 := math.Float64bits(v64)

			v32, err32 := strconv.ParseFloat(clean, 32)
			if err32 != nil && !math.IsInf(v32, 0) {
				t.Fatalf("strconv.ParseFloat32(%q): %v", clean, err32)
			}
			want32 := uint64(math.Float32bits(float32(v32)))

			fmt.Fprintf(&src, "    var d%d: f64 = %s\n", i, lit)
			fmt.Fprintf(&src, "    if unsafe { ((&d%d) as *u64)[0] } != 0x%x { return %d }\n", i, want64, (i-lo)*2+1)
			fmt.Fprintf(&src, "    var s%d: f32 = %s\n", i, lit)
			fmt.Fprintf(&src, "    if unsafe { u64(((&s%d) as *u32)[0]) } != 0x%x { return %d }\n", i, want32, (i-lo)*2+2)
		}
		src.WriteString("    return 0\n}\n")
	}

	src.WriteString("fn main() -> i32 {\n")
	for c := 0; c < numChunks; c++ {
		fmt.Fprintf(&src, "    let r%d = check_%d()\n", c, c)
		fmt.Fprintf(&src, "    if r%d != 0 { return %d }\n", c, (c%200)+1)
	}
	src.WriteString("    return 0\n}\n")

	pillPath := filepath.Join(dir, "float_1000.pill")
	if err := os.WriteFile(pillPath, []byte(src.String()), 0644); err != nil {
		t.Fatal(err)
	}

	for _, backend := range []struct {
		name string
		args []string
	}{
		{"mir", []string{"build", pillPath, "-o"}},
		{"ast", []string{"build", "--ast", pillPath, "-o"}},
	} {
		exe := filepath.Join(dir, "float_1000_"+backend.name+".exe")
		args := append(backend.args, exe)
		if out, err := exec.Command(pillc, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s build failed: %v\n%s", backend.name, err, string(out))
		}
		if rc := runExeExit(t, exe); rc != 0 {
			t.Fatalf("%s float literal check failed with exit %d (chunk %d)", backend.name, rc, rc-1)
		}
	}
}

func TestFloatLiteralUntypedTypingAndMandel(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `
fn take_f32(x: f32) -> u32 {
    unsafe {
        var v = x
        return ((&v) as *u32)[0]
    }
}
fn take_f64(x: f64) -> u64 {
    unsafe {
        var v = x
        return ((&v) as *u64)[0]
    }
}
fn ret_f32() -> f32 { return 0.1 }
fn ret_f64() -> f64 { return 0.1 }
fn main() -> i32 {
    unsafe {
        // Default untyped float is f64
        let d = 0.0075
        var dv = d
        if ((&dv) as *u64)[0] != 0x3f7eb851eb851eb8 { return 1 }

        // Untyped division stays f64
        let div = 75.0 / 10000.0
        var divv = div
        if ((&divv) as *u64)[0] != 0x3f7eb851eb851eb8 { return 2 }

        // Untyped 1.0 + 1e-8 is f64 (distinct from 1.0)
        let small = 1.0 + 1e-8
        if small == 1.0 { return 3 }

        // f32 * literal and literal * f32 stay f32 (1.0 + 1e-8 rounds to 1.0 in f32)
        let one32: f32 = 1.0
        let p1 = one32 * (1.0 + 1e-8)
        let p2 = (1.0 + 1e-8) * one32
        var p1v = p1
        var p2v = p2
        if ((&p1v) as *u32)[0] != 0x3f800000 { return 4 }
        if ((&p2v) as *u32)[0] != 0x3f800000 { return 5 }

        // f32 + literal stays f32
        let s1 = one32 + 1e-8
        let s2 = 1e-8 + one32
        var s1v = s1
        var s2v = s2
        if ((&s1v) as *u32)[0] != 0x3f800000 { return 6 }
        if ((&s2v) as *u32)[0] != 0x3f800000 { return 7 }

        // Argument and return context propagation
        if take_f32(0.1) != 0x3dcccccd { return 8 }
        if take_f64(0.1) != 0x3fb999999999999a { return 9 }
        var r32 = ret_f32()
        var r64 = ret_f64()
        if ((&r32) as *u32)[0] != 0x3dcccccd { return 10 }
        if ((&r64) as *u64)[0] != 0x3fb999999999999a { return 11 }

        // Direct cast avoids double rounding
        var dr: f32 = f32(1.0000000596046447753906250000000000000001)
        if ((&dr) as *u32)[0] != 0x3f800001 { return 12 }
        var dr2: f32 = 1.0000000596046447753906250000000000000001 as f32
        if ((&dr2) as *u32)[0] != 0x3f800001 { return 13 }

        return 0
    }
}
`
	pillPath := filepath.Join(dir, "float_typing.pill")
	if err := os.WriteFile(pillPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	for _, backend := range []struct {
		name string
		args []string
	}{
		{"mir", []string{"build", pillPath, "-o"}},
		{"ast", []string{"build", "--ast", pillPath, "-o"}},
	} {
		exe := filepath.Join(dir, "float_typing_"+backend.name+".exe")
		args := append(backend.args, exe)
		if out, err := exec.Command(pillc, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s build failed: %v\n%s", backend.name, err, string(out))
		}
		if rc := runExeExit(t, exe); rc != 0 {
			t.Fatalf("%s float typing check failed with exit %d", backend.name, rc)
		}
	}

	// Verify mandel.pill returns exact 162 on both backends.
	mandelSrc := filepath.Join("..", "benchmarks", "probes", "mandel.pill")
	for _, backend := range []struct {
		name string
		args []string
	}{
		{"mir", []string{"build", mandelSrc, "-o"}},
		{"ast", []string{"build", "--ast", mandelSrc, "-o"}},
	} {
		exe := filepath.Join(dir, "mandel_"+backend.name+".exe")
		args := append(backend.args, exe)
		if out, err := exec.Command(pillc, args...).CombinedOutput(); err != nil {
			t.Fatalf("mandel %s build failed: %v\n%s", backend.name, err, string(out))
		}
		if rc := runExeExit(t, exe); rc != 162 {
			t.Fatalf("mandel %s returned %d, want 162", backend.name, rc)
		}
	}
}

func TestFloatSpecialValuesNaNInfNegZero(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `
fn main() -> i32 {
    unsafe {
        let z64: f64 = 0.0
        let o64: f64 = 1.0
        let nan64: f64 = z64 / z64
        let pinf64: f64 = o64 / z64
        let ninf64: f64 = -o64 / z64
        var nz64: f64 = -z64

        // IEEE-754 NaN comparisons (both setcc and branch paths)
        if nan64 == nan64 { return 1 }
        if nan64 == o64 { return 2 }
        if not (nan64 != nan64) { return 3 }
        if not (nan64 != o64) { return 4 }
        if nan64 < o64 or nan64 <= o64 or nan64 > o64 or nan64 >= o64 { return 5 }
        if o64 < nan64 or o64 <= nan64 or o64 > nan64 or o64 >= nan64 { return 6 }

        // Value-returning comparisons (not fused into branches)
        let eq_nan = nan64 == nan64
        let ne_nan = nan64 != nan64
        if eq_nan { return 7 }
        if not ne_nan { return 8 }

        // Infinities and -0.0
        if not (pinf64 > o64 and ninf64 < o64 and pinf64 == pinf64 and pinf64 != ninf64) { return 9 }
        if not (nz64 == z64) { return 10 }
        if ((&nz64) as *u64)[0] != 0x8000000000000000 { return 11 }

        // f32 NaN and -0.0
        let z32: f32 = 0.0
        let o32: f32 = 1.0
        let nan32: f32 = z32 / z32
        var nz32: f32 = -z32
        if nan32 == nan32 { return 12 }
        if not (nan32 != nan32) { return 13 }
        if nan32 < o32 or nan32 <= o32 or nan32 > o32 or nan32 >= o32 { return 14 }
        if not (nz32 == z32) { return 15 }
        if ((&nz32) as *u32)[0] != 0x80000000 { return 16 }

        return 0
    }
}
`
	pillPath := filepath.Join(dir, "float_specials.pill")
	if err := os.WriteFile(pillPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	for _, backend := range []struct {
		name string
		args []string
	}{
		{"mir", []string{"build", pillPath, "-o"}},
		{"ast", []string{"build", "--ast", pillPath, "-o"}},
	} {
		exe := filepath.Join(dir, "float_specials_"+backend.name+".exe")
		args := append(backend.args, exe)
		if out, err := exec.Command(pillc, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s build failed: %v\n%s", backend.name, err, string(out))
		}
		if rc := runExeExit(t, exe); rc != 0 {
			t.Fatalf("%s float specials check failed with exit %d", backend.name, rc)
		}
	}
}
