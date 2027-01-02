package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMilestone4LayoutContractsAndVerifyPassWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	// 1. Positive runtime test: @soa 32B alignment, @no_padding, @page(4096), @verify page scans.
	posSrc := `
import std.db.olap.column { ColumnI64, ColumnBatch }
import std.db.verify_scan { verified_page_sum_keys, verified_page_sum_vals }

@no_padding
struct ExactHeader {
    a: u64,
    b: u32,
    c: u32,
}

@page(4096)
struct ExactPage {
    hdr: ExactHeader,
    body: [u8; 4080],
}

fn main() -> i32 {
    if @align_of(ColumnI64) < 32 { return 1 }
    if (@offset_of(ColumnBatch, col_group) % 32) != 0 { return 2 }
    if (@offset_of(ColumnBatch, col_price) % 32) != 0 { return 3 }
    if (@offset_of(ColumnBatch, col_amount) % 32) != 0 { return 4 }
    if @size_of(ExactHeader) != 16 { return 5 }
    if @size_of(ExactPage) != 4096 or @align_of(ExactPage) != 4096 { return 6 }

    var keys: [u64; 250] = [0; 250]
    var vals: [u64; 250] = [0; 250]
    var i: usize = 0
    while i < 250 {
        keys[i] = u64(i + 1)
        vals[i] = u64((i + 1) * 3)
        i += 1
    }
    if verified_page_sum_keys(keys, 0) != 0 { return 10 }
    if verified_page_sum_keys(keys, 1) != 1 { return 11 }
    if verified_page_sum_keys(keys, 250) != 31375 { return 12 }
    if verified_page_sum_keys(keys, 251) != 0 { return 13 }
    if verified_page_sum_vals(vals, 250) != 94125 { return 14 }
    if verified_page_sum_vals(vals, 300) != 0 { return 15 }
    return 0
}
`
	posPath := filepath.Join(dir, "m4_layout_pos.pill")
	if err := os.WriteFile(posPath, []byte(posSrc), 0644); err != nil {
		t.Fatal(err)
	}
	runMilestone4Targets(t, pillc, root, posPath, true)

	// 2. MIR check: zero bounds_check instructions inside verified_page_sum_keys and verified_page_sum_vals.
	cmd := exec.Command(pillc, "mir", posPath)
	cmd.Dir = root
	mirOut, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pillc mir failed: %v\n%s", err, mirOut)
	}
	for _, fnName := range []string{"verified_page_sum_keys", "verified_page_sum_vals"} {
		inFn := false
		sawFn := false
		for _, ln := range strings.Split(string(mirOut), "\n") {
			if strings.HasPrefix(ln, "fn @") && strings.Contains(ln, fnName) {
				inFn = true
				sawFn = true
			} else if inFn && strings.HasPrefix(ln, "fn @") {
				inFn = false
			}
			if inFn && strings.Contains(ln, "bounds_check") {
				t.Fatalf("expected zero bounds_check inside %s, found: %s", fnName, ln)
			}
		}
		if !sawFn {
			t.Fatalf("function %s missing from MIR dump", fnName)
		}
	}

	// 3. Negative compile-time contract rejections.
	negCases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "no_padding_internal",
			src:  "@no_padding struct Padded1 { a: u8, b: u64 }\nfn main() -> i32 { return 0 }\n",
			want: "@no_padding contract violated",
		},
		{
			name: "no_padding_tail",
			src:  "@no_padding struct Padded2 { a: u64, b: u8 }\nfn main() -> i32 { return 0 }\n",
			want: "@no_padding contract violated",
		},
		{
			name: "no_padding_nested",
			src:  "struct PaddedInner { a: u8, b: u32 }\n@no_padding struct NestedPad { inner: PaddedInner, x: u64 }\nfn main() -> i32 { return 0 }\n",
			want: "@no_padding contract violated",
		},
		{
			name: "page_size_mismatch",
			src:  "@page(4096) struct BadPage { data: [u8; 4092] }\nfn main() -> i32 { return 0 }\n",
			want: "@page(N) contract violated",
		},
		{
			name: "soa_packed_conflict",
			src:  "@soa @packed struct Conflict { a: [u64; 32] }\nfn main() -> i32 { return 0 }\n",
			want: "@soa cannot be combined with @packed",
		},
		{
			name: "verify_provable_oob",
			src:  "@verify fn bad_oob(a: [u64; 250]) -> u64 { return a[250] }\nfn main() -> i32 { return 0 }\n",
			want: "@verify failed: provable out-of-bounds index",
		},
	}
	for _, nc := range negCases {
		p := filepath.Join(dir, nc.name+".pill")
		if err := os.WriteFile(p, []byte(nc.src), 0644); err != nil {
			t.Fatal(err)
		}
		outExe := filepath.Join(dir, nc.name+".exe")
		c := exec.Command(pillc, "build", p, "-o", outExe)
		c.Dir = root
		out, err := c.CombinedOutput()
		if err == nil {
			t.Fatalf("case %s unexpectedly compiled cleanly", nc.name)
		}
		if !strings.Contains(string(out), nc.want) {
			t.Fatalf("case %s error mismatch: want substring %q, got:\n%s", nc.name, nc.want, out)
		}
	}

	// 4. Soundness test: mutating `lim = 300` AFTER guard must NOT have bounds_check falsely eliminated.
	soundSrc := `
@verify
fn mutated_lim_sum(keys: [u64; 250], num_keys: u16) -> u64 {
    if num_keys > 250 { return 0 }
    var lim = usize(num_keys)
    lim = 300
    var sum: u64 = 0
    var i: usize = 0
    while i < lim {
        sum = sum + keys[i]
        i += 1
    }
    return sum
}
fn main() -> i32 {
    var k: [u64; 250] = [1; 250]
    let _s = mutated_lim_sum(k, 10)
    return 0
}
`
	soundPath := filepath.Join(dir, "m4_verify_soundness.pill")
	if err := os.WriteFile(soundPath, []byte(soundSrc), 0644); err != nil {
		t.Fatal(err)
	}
	soundExe := filepath.Join(dir, "m4_verify_soundness.exe")
	cb := exec.Command(pillc, "build", soundPath, "-o", soundExe)
	cb.Dir = root
	if out, err := cb.CombinedOutput(); err != nil {
		t.Fatalf("soundness test build failed: %v\n%s", err, out)
	}
	runErr := exec.Command(soundExe).Run()
	if runErr == nil {
		t.Fatalf("soundness test unexpectedly exited 0; bounds check was falsely eliminated!")
	}
}

func TestMilestone4OlapColumnarAndAvx2DisasmWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.core.alloc { * }
import std.db.olap.selection { * }
import std.db.olap.column { * }
import std.db.olap.filter { * }
import std.db.olap.aggregate { * }

fn check_sel_eq(a: let SelectionVec, b: let SelectionVec) -> bool {
    if a.count != b.count { return false }
    var i: usize = 0
    let n = usize(a.count)
    while i < n {
        if a.indices[i] != b.indices[i] { return false }
        i += 1
    }
    return true
}

fn fill_edges_i64(c: inout ColumnI64) {
    let min_i64: i64 = -9223372036854775807 - 1
    let max_i64: i64 = 9223372036854775807
    col_set_all_valid(inout c.validity)
    c.has_nulls = false
    var i: usize = 0
    while i < 2048 {
        let m = i % 6
        if m == 0 { c.data[i] = min_i64 }
        else if m == 1 { c.data[i] = max_i64 }
        else if m == 2 { c.data[i] = 0 }
        else if m == 3 { c.data[i] = -1 }
        else if m == 4 { c.data[i] = i64(i) - 1000 }
        else { c.data[i] = 1000 - i64(i) }
        i += 1
    }
}

fn fill_edges_u64(c: inout ColumnU64) {
    col_set_all_valid(inout c.validity)
    c.has_nulls = false
    var i: usize = 0
    while i < 2048 {
        let m = i % 6
        if m == 0 { c.data[i] = 0 }
        else if m == 1 { c.data[i] = 0x7FFFFFFFFFFFFFFF }
        else if m == 2 { c.data[i] = 0x8000000000000000 }
        else if m == 3 { c.data[i] = 0xFFFFFFFFFFFFFFFF }
        else if m == 4 { c.data[i] = 42 }
        else { c.data[i] = u64(i) * 13 }
        i += 1
    }
}

fn fill_edges_i32(c: inout ColumnI32) {
    col_set_all_valid(inout c.validity)
    c.has_nulls = false
    var i: usize = 0
    while i < 2048 {
        let m = i % 5
        if m == 0 { c.data[i] = -2147483647 - 1 }
        else if m == 1 { c.data[i] = 2147483647 }
        else if m == 2 { c.data[i] = 0 }
        else if m == 3 { c.data[i] = -1 }
        else { c.data[i] = i32(i) - 500 }
        i += 1
    }
}

fn main() -> i32 {
    unsafe {
        var c64 = pill_alloc_zeroed(usize(@size_of(ColumnI64)), 32) as *mut ColumnI64
        var cu64 = pill_alloc_zeroed(usize(@size_of(ColumnU64)), 32) as *mut ColumnU64
        var c32 = pill_alloc_zeroed(usize(@size_of(ColumnI32)), 32) as *mut ColumnI32
        var batch = pill_alloc_zeroed(usize(@size_of(ColumnBatch)), 32) as *mut ColumnBatch
        if (c64 as usize) == 0 or (cu64 as usize) == 0 or (c32 as usize) == 0 or (batch as usize) == 0 { return 1 }

        fill_edges_i64(inout c64[0])
        fill_edges_u64(inout cu64[0])
        fill_edges_i32(inout c32[0])

        var sv = sel_empty()
        var ss = sel_empty()
        var lens: [usize; 9] = [0, 1, 3, 4, 7, 8, 9, 2047, 2048]
        var li: usize = 0
        while li < 9 {
            let n = lens[li]
            vec_filter_gt_i64(c64 as *ColumnI64, n, 0, inout sv)
            scalar_filter_gt_i64(c64 as *ColumnI64, n, 0, inout ss)
            if not check_sel_eq(sv, ss) { return 10 + i32(li) }

            vec_filter_eq_u64(cu64 as *ColumnU64, n, 42, inout sv)
            scalar_filter_eq_u64(cu64 as *ColumnU64, n, 42, inout ss)
            if not check_sel_eq(sv, ss) { return 20 + i32(li) }

            vec_filter_gt_u64(cu64 as *ColumnU64, n, 0x7FFFFFFFFFFFFFFF, inout sv)
            scalar_filter_gt_u64(cu64 as *ColumnU64, n, 0x7FFFFFFFFFFFFFFF, inout ss)
            if not check_sel_eq(sv, ss) { return 30 + i32(li) }

            vec_filter_gt_i32(c32 as *ColumnI32, n, -1, inout sv)
            scalar_filter_gt_i32(c32 as *ColumnI32, n, -1, inout ss)
            if not check_sel_eq(sv, ss) { return 40 + i32(li) }

            // Test sums match scalar oracle.
            let vsum = vec_sum_all_i64(c64 as *ColumnI64, n)
            var rsum: i64 = 0
            var ri: usize = 0
            while ri < n { rsum = rsum + c64[0].data[ri]; ri += 1 }
            if vsum != rsum { return 50 + i32(li) }
            li += 1
        }

        // Test NULL validity bitmask filtering and summation.
        c64[0].has_nulls = true
        var ni: usize = 0
        while ni < 2048 {
            if (ni % 7) == 0 { col_set_null(inout c64[0].validity, ni) }
            ni += 1
        }
        vec_filter_gt_i64(c64 as *ColumnI64, 2048, 0, inout sv)
        scalar_filter_gt_i64(c64 as *ColumnI64, 2048, 0, inout ss)
        if not check_sel_eq(sv, ss) { return 60 }
        let nsum_v = vec_sum_selected_i64(c64 as *ColumnI64, sv)
        var nsum_s: i64 = 0
        ni = 0
        while ni < 2048 {
            if (ni % 7) != 0 and c64[0].data[ni] > 0 { nsum_s = nsum_s + c64[0].data[ni] }
            ni += 1
        }
        if nsum_v != nsum_s { return 61 }

        // Test 500,000-row filtered GROUP BY (64 groups) vs exact scalar reference.
        var gb = group_by_new(64)
        var ref_sum: [i64; 64] = [0; 64]
        var ref_cnt: [u64; 64] = [0; 64]
        let total_rows: usize = 500000
        let thresh: i64 = 750
        var done: usize = 0
        var x: u64 = 0x123456789ABCDEF0
        col_set_all_valid(inout batch[0].col_group.validity)
        col_set_all_valid(inout batch[0].col_price.validity)
        col_set_all_valid(inout batch[0].col_amount.validity)
        batch[0].col_group.has_nulls = false
        batch[0].col_price.has_nulls = false
        batch[0].col_amount.has_nulls = false

        while done < total_rows {
            var n = total_rows - done
            if n > 2048 { n = 2048 }
            batch[0].len = n
            var r: usize = 0
            while r < n {
                x = x * 6364136223846793005 + 1442695040888963407
                let g = (x >> 40) & 63
                let p = i64((x >> 20) % 1000)
                let a = i64((x >> 8) % 500) - 100
                batch[0].col_group.data[r] = g
                batch[0].col_price.data[r] = p
                batch[0].col_amount.data[r] = a
                if p > thresh {
                    ref_sum[usize(g)] = ref_sum[usize(g)] + a
                    ref_cnt[usize(g)] = ref_cnt[usize(g)] + 1
                }
                r += 1
            }
            vec_filter_gt_i64(&batch[0].col_price, n, thresh, inout sv)
            vec_hash_group_by_sum(inout gb, &batch[0].col_group, &batch[0].col_amount, sv)
            done += n
        }
        if group_by_len(gb) != 64 { return 70 }
        var gi: u64 = 0
        while gi < 64 {
            var gs: i64 = 0
            var gc: u64 = 0
            if not group_by_get_sum(gb, gi, inout gs, inout gc) { return 71 }
            if gs != ref_sum[usize(gi)] or gc != ref_cnt[usize(gi)] { return 72 }
            gi += 1
        }

        pill_alloc_free(c64 as *mut u8, usize(@size_of(ColumnI64)), 32)
        pill_alloc_free(cu64 as *mut u8, usize(@size_of(ColumnU64)), 32)
        pill_alloc_free(c32 as *mut u8, usize(@size_of(ColumnI32)), 32)
        pill_alloc_free(batch as *mut u8, usize(@size_of(ColumnBatch)), 32)
        return 0
    }
}
`
	srcPath := filepath.Join(dir, "m4_olap.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	runMilestone4Targets(t, pillc, root, srcPath, true)

	if wslAvailable() {
		linBin := filepath.Join(dir, "m4_olap_linux")
		wslPathCmd := exec.Command("wsl", "wslpath", "-u", filepath.ToSlash(linBin))
		wpb, err := wslPathCmd.Output()
		if err != nil {
			t.Fatalf("wslpath failed: %v", err)
		}
		wslBin := strings.TrimSpace(string(wpb))
		sh := fmt.Sprintf(`set -euo pipefail
cp %q /tmp/m4_olap_dis_chk
trap 'rm -f /tmp/m4_olap_dis_chk' EXIT
seg=$(readelf -lW /tmp/m4_olap_dis_chk | awk '/LOAD/ && /R E/ {print $2, $5; exit}')
read -r off filesz <<< "$seg"
objdump -D -b binary -m i386:x86-64 --start-address="$off" --stop-address="$((off + filesz))" /tmp/m4_olap_dis_chk
`, wslBin)
		cmd := exec.Command("wsl", "bash", "-s")
		cmd.Stdin = strings.NewReader(sh)
		disOut, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("objdump failed: %v\n%s", err, disOut)
		}
		dis := string(disOut)
		for _, ins := range []string{"vpcmpgtq", "vpcmpeqq", "vpcmpgtd", "vmovmskpd", "vmovmskps", "tzcnt"} {
			if !strings.Contains(dis, ins) {
				t.Fatalf("expected AVX2/BMI instruction %q in m4_olap_linux .text disassembly", ins)
			}
		}
	}
}
