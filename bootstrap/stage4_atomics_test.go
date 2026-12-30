package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestStage4AtomicsDisassemblyAndOptimizerBarrier(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	// 1. Disassembly check on Linux ELF64 for real hardware instructions
	src := `
import std.sync.atomic { * }

fn exercise_all(p64: *mut i64, p32: *mut i32) -> i64 {
    unsafe {
        atomic_store_i64(p64, 1, 4)
        let l64 = atomic_load_i64(p64, 1)
        let a64 = atomic_xadd_i64(p64, 5, 3)
        let x64 = atomic_xchg_i64(p64, 9, 4)
        let c64 = atomic_cmpxchg_i64(p64, 9, 11, 4)

        atomic_store_i32(p32, 2, 4)
        let l32 = i64(atomic_load_i32(p32, 1))
        let a32 = i64(atomic_xadd_i32(p32, 3, 3))
        let x32 = i64(atomic_xchg_i32(p32, 7, 4))
        let c32 = i64(atomic_cmpxchg_i32(p32, 7, 13, 4))

        atomic_fence(4)
        cpu_pause()
        return l64 + a64 + x64 + c64 + l32 + a32 + x32 + c32
    }
}

fn main() -> i32 {
    var v64: i64 = 0
    var v32: i32 = 0
    let r = exercise_all(unsafe { &v64 }, unsafe { &v32 })
    if r == 0 { return 1 }
    return 0
}
`
	srcPath := filepath.Join(dir, "atomics_dis.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	if _, err := exec.LookPath("wsl"); err == nil {
		elfPath := filepath.Join(dir, "atomics_dis")
		cmd := exec.Command(pillc, "build", "--target=linux", srcPath, "-o", elfPath)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("linux build failed: %v\n%s", err, string(out))
		}
		elfBytes, err := os.ReadFile(elfPath)
		if err != nil {
			t.Fatal(err)
		}
		if len(elfBytes) < 64 {
			t.Fatalf("ELF too small: %d", len(elfBytes))
		}
		phoff := binary.LittleEndian.Uint64(elfBytes[32:40])
		phentsize := int(binary.LittleEndian.Uint16(elfBytes[54:56]))
		phnum := int(binary.LittleEndian.Uint16(elfBytes[56:58]))
		var textOff, textSize uint64
		for i := 0; i < phnum; i++ {
			off := int(phoff) + i*phentsize
			pType := binary.LittleEndian.Uint32(elfBytes[off : off+4])
			pFlags := binary.LittleEndian.Uint32(elfBytes[off+4 : off+8])
			if pType == 1 && (pFlags&1) != 0 { // PT_LOAD with PF_X
				textOff = binary.LittleEndian.Uint64(elfBytes[off+8 : off+16])
				textSize = binary.LittleEndian.Uint64(elfBytes[off+32 : off+40])
				break
			}
		}
		if textSize == 0 {
			t.Fatalf("no executable PT_LOAD segment found in %s", elfPath)
		}
		abs, _ := filepath.Abs(elfPath)
		wslPath := "/mnt/" + strings.ToLower(abs[:1]) + filepath.ToSlash(abs[2:])
		script := fmt.Sprintf("objdump -D -b binary -m i386:x86-64 --start-address=0x%x --stop-address=0x%x %q\n", textOff, textOff+textSize, wslPath)
		ocmd := exec.Command("wsl", "bash", "-s")
		ocmd.Stdin = strings.NewReader(script)
		out, err := ocmd.CombinedOutput()
		if err != nil {
			t.Fatalf("objdump failed: %v\n%s", err, string(out))
		}
		dis := strings.ToLower(string(out))
		checks := []struct {
			name string
			re   string
		}{
			{"lock xadd", `lock\s+xadd`},
			{"lock cmpxchg", `lock\s+cmpxchg`},
			{"xchg", `\bxchg\b`},
			{"mfence", `\bmfence\b`},
			{"pause", `\bpause\b`},
		}
		for _, ck := range checks {
			if !regexp.MustCompile(ck.re).MatchString(dis) {
				t.Fatalf("expected instruction %q in disassembly:\n%s", ck.name, dis)
			}
		}
	} else {
		t.Log("WSL unavailable; skipping objdump disassembly check")
	}

	// 2. Optimizer barrier check via `pillc mir`
	barSrc := `
fn barrier_torture(plain: *mut i64, flag: *mut i64) -> i64 {
    unsafe {
        *plain = 1
        atomic_store_i64(flag, 1, 4)
        let a = *plain
        atomic_fence(4)
        let b = *plain
        return a + b
    }
}

fn main() -> i32 {
    var x: i64 = 0
    var f: i64 = 0
    let r = barrier_torture(unsafe { &x }, unsafe { &f })
    if r != 2 { return 1 }
    return 0
}
`
	barPath := filepath.Join(dir, "barrier.pill")
	if err := os.WriteFile(barPath, []byte(barSrc), 0644); err != nil {
		t.Fatal(err)
	}
	mcmd := exec.Command(pillc, "mir", barPath)
	mcmd.Dir = root
	mout, err := mcmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pillc mir failed: %v\n%s", err, string(mout))
	}
	mirText := string(mout)
	if !strings.Contains(mirText, "atomic_store") {
		t.Fatalf("atomic_store was eliminated by optimizer:\n%s", mirText)
	}
	if !strings.Contains(mirText, "fence") {
		t.Fatalf("fence was eliminated by optimizer:\n%s", mirText)
	}
	idx := strings.Index(mirText, "fn @barrier_torture")
	if idx < 0 {
		t.Fatalf("missing barrier_torture in MIR:\n%s", mirText)
	}
	body := mirText[idx:]
	if end := strings.Index(body, "\n}"); end >= 0 {
		body = body[:end]
	}
	loads := strings.Count(body, " = load ")
	if loads < 2 {
		t.Fatalf("expected >= 2 loads of *plain after atomic_store and fence (got %d):\n%s", loads, body)
	}
}

func TestStage4AtomicsWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	// Single-threaded parity test (Windows MIR + Linux ELF64)
	seqSrc := `
import std.sync.atomic { * }

pea fn pea_atomic_ops() -> i64 {
    var a = AtomicI64.new(10)
    let old = a.fetch_add(5, ORDER_ACQ_REL())
    if old != 10 { return -1 }
    if a.load(ORDER_ACQUIRE()) != 15 { return -2 }
    if not a.compare_exchange(15, 42, ORDER_SEQ_CST()) { return -3 }
    if a.compare_exchange(15, 99, ORDER_SEQ_CST()) { return -4 }
    if a.load(ORDER_SEQ_CST()) != 42 { return -5 }
    fence(ORDER_SEQ_CST())
    spin_hint()
    return a.swap(7, ORDER_SEQ_CST())
}

fn main() -> i32 {
    if pea_atomic_ops() != 42 { return 1 }

    var a32 = AtomicI32.new(-1)
    if a32.load(ORDER_RELAXED()) != -1 { return 2 }
    if a32.fetch_add(-4, ORDER_ACQ_REL()) != -1 { return 3 }
    if a32.load(ORDER_ACQUIRE()) != -5 { return 4 }
    if a32.swap(100, ORDER_SEQ_CST()) != -5 { return 5 }
    if a32.compare_exchange_val(50, 200, ORDER_SEQ_CST()) != 100 { return 6 }
    if a32.compare_exchange_val(100, 200, ORDER_SEQ_CST()) != 100 { return 7 }
    if a32.load(ORDER_SEQ_CST()) != 200 { return 8 }

    var au64 = AtomicU64.new(0xFFFFFFFF00000001)
    if au64.fetch_sub(2, ORDER_SEQ_CST()) != 0xFFFFFFFF00000001 { return 9 }
    if au64.load(ORDER_SEQ_CST()) != 0xFFFFFFFEFFFFFFFF { return 10 }

    var au32 = AtomicU32.new(0xFFFFFFFF)
    if au32.fetch_add(2, ORDER_SEQ_CST()) != 0xFFFFFFFF { return 11 }
    if au32.load(ORDER_SEQ_CST()) != 1 { return 12 }

    var ab = AtomicBool.new(false)
    if ab.load(ORDER_ACQUIRE()) { return 13 }
    ab.store(true, ORDER_RELEASE())
    if not ab.load(ORDER_ACQUIRE()) { return 14 }
    if not ab.swap(false, ORDER_SEQ_CST()) { return 15 }
    if not ab.compare_exchange(false, true, ORDER_SEQ_CST()) { return 16 }
    if ab.compare_exchange(false, true, ORDER_SEQ_CST()) { return 17 }
    return 0
}
`
	seqPath := filepath.Join(dir, "seq.pill")
	if err := os.WriteFile(seqPath, []byte(seqSrc), 0644); err != nil {
		t.Fatal(err)
	}
	winSeq := filepath.Join(dir, "seq.exe")
	cmd := exec.Command(pillc, "build", seqPath, "-o", winSeq)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win seq build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winSeq).CombinedOutput(); err != nil {
		t.Fatalf("win seq run failed: %v\n%s", err, string(out))
	}
	if _, err := exec.LookPath("wsl"); err == nil {
		linSeq := filepath.Join(dir, "seq_lin")
		cmd = exec.Command(pillc, "build", "--target=linux", seqPath, "-o", linSeq)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("lin seq build failed: %v\n%s", err, string(out))
		}
		if rc, out := runLinuxElfResolved(t, linSeq); rc != 0 {
			t.Fatalf("lin seq exited %d (out: %s)", rc, out)
		}
	}

	// Real multi-threaded Windows stress & litmus tests (4 OS threads via CreateThread)
	mtSrc := `
import std.core.alloc { * }
import std.sync.atomic { * }

extern "C" fn CreateThread(
    lpThreadAttributes: *mut u8,
    dwStackSize: u64,
    lpStartAddress: *u8,
    lpParameter: *mut u8,
    dwCreationFlags: u32,
    lpThreadId: *mut u32,
) -> i64
extern "C" fn WaitForSingleObject(hHandle: i64, dwMilliseconds: u32) -> u32
extern "C" fn CloseHandle(hObject: i64) -> i32

struct Shared {
    cnt64: i64,
    cnt32: i32,
    pad0: i32,
    cas64: i64,
    mp_data: i64,
    mp_flag: i64,
    mp_bad: i64,
    sb_x: i64,
    sb_y: i64,
    sb_r1: i64,
    sb_r2: i64,
    sb_go: i64,
    sb_done: i64,
    sb_bad: i64,
}

struct WorkerArg {
    shared: *mut Shared,
    tid: i64,
}

fn spawn_worker(code: *u8, arg: *mut WorkerArg) -> i64 {
    unsafe {
        let slot = pill_alloc_zeroed(8, 8) as *mut u64
        slot[0] = u64(arg as usize)
        var tid: u32 = 0
        return CreateThread(0 as *mut u8, 0, code, slot as *mut u8, 0, &tid)
    }
}

fn worker_fetch_add(w: *mut WorkerArg) -> u32 {
    unsafe {
        let s = (*w).shared
        var i: i64 = 0
        while i < 100000 {
            let _o1 = atomic_i64_ptr_fetch_add(&(*s).cnt64, 1, ORDER_ACQ_REL())
            let _o2 = atomic_i32_ptr_fetch_add(&(*s).cnt32, 1, ORDER_ACQ_REL())
            i += 1
        }
    }
    return 0
}

fn worker_cas(w: *mut WorkerArg) -> u32 {
    unsafe {
        let s = (*w).shared
        var i: i64 = 0
        while i < 50000 {
            while true {
                let cur = atomic_i64_ptr_load(&(*s).cas64, ORDER_RELAXED())
                let prev = atomic_i64_ptr_cas(&(*s).cas64, cur, cur + 1, ORDER_ACQ_REL())
                if prev == cur { break }
                spin_hint()
            }
            i += 1
        }
    }
    return 0
}

fn worker_mp(w: *mut WorkerArg) -> u32 {
    unsafe {
        let s = (*w).shared
        let id = (*w).tid
        var i: i64 = 1
        while i <= 100000 {
            if id == 0 {
                (*s).mp_data = i * 7 + 3
                atomic_i64_ptr_store(&(*s).mp_flag, i, ORDER_RELEASE())
                // Wait for consumer acknowledgment so producer does not overwrite before read
                while atomic_i64_ptr_load(&(*s).sb_go, ORDER_ACQUIRE()) < i {
                    spin_hint()
                }
            } else {
                while atomic_i64_ptr_load(&(*s).mp_flag, ORDER_ACQUIRE()) < i {
                    spin_hint()
                }
                if (*s).mp_data != i * 7 + 3 {
                    let _b = atomic_i64_ptr_fetch_add(&(*s).mp_bad, 1, ORDER_RELAXED())
                }
                atomic_i64_ptr_store(&(*s).sb_go, i, ORDER_RELEASE())
            }
            i += 1
        }
    }
    return 0
}

fn worker_sb(w: *mut WorkerArg) -> u32 {
    unsafe {
        let s = (*w).shared
        let id = (*w).tid
        var i: i64 = 1
        while i <= 50000 {
            while atomic_i64_ptr_load(&(*s).sb_go, ORDER_ACQUIRE()) != i {
                spin_hint()
            }
            if id == 0 {
                atomic_i64_ptr_store(&(*s).sb_x, 1, ORDER_SEQ_CST())
                s[0].sb_r1 = atomic_i64_ptr_load(&(*s).sb_y, ORDER_SEQ_CST())
            } else {
                atomic_i64_ptr_store(&(*s).sb_y, 1, ORDER_SEQ_CST())
                s[0].sb_r2 = atomic_i64_ptr_load(&(*s).sb_x, ORDER_SEQ_CST())
            }
            let _d = atomic_i64_ptr_fetch_add(&(*s).sb_done, 1, ORDER_SEQ_CST())
            while atomic_i64_ptr_load(&(*s).sb_go, ORDER_ACQUIRE()) == i {
                spin_hint()
            }
            i += 1
        }
    }
    return 0
}

fn main() -> i32 {
    unsafe {
        let s = pill_alloc_zeroed(256, 8) as *mut Shared
        var args: [WorkerArg; 4] = [
            WorkerArg { shared: s, tid: 0 },
            WorkerArg { shared: s, tid: 1 },
            WorkerArg { shared: s, tid: 2 },
            WorkerArg { shared: s, tid: 3 },
        ]
        var dummy: *mut WorkerArg = 0 as *mut WorkerArg

        // 1. Contended fetch_add (4 threads x 100,000 == 400,000)
        let c_fa: own fn() -> u32 = move || worker_fetch_add(dummy)
        let code_fa = ((&c_fa) as *u64)[0] as *u8
        var hs: [i64; 4] = [0; 4]
        var i: usize = 0
        while i < 4 {
            hs[i] = spawn_worker(code_fa, &args[i])
            i += 1
        }
        i = 0
        while i < 4 {
            WaitForSingleObject(hs[i], 0xFFFFFFFF)
            CloseHandle(hs[i])
            i += 1
        }
        if (*s).cnt64 != 400000 { return 1 }
        if (*s).cnt32 != 400000 { return 2 }

        // 2. Contended CAS loop (4 threads x 50,000 == 200,000)
        let c_cas: own fn() -> u32 = move || worker_cas(dummy)
        let code_cas = ((&c_cas) as *u64)[0] as *u8
        i = 0
        while i < 4 {
            hs[i] = spawn_worker(code_cas, &args[i])
            i += 1
        }
        i = 0
        while i < 4 {
            WaitForSingleObject(hs[i], 0xFFFFFFFF)
            CloseHandle(hs[i])
            i += 1
        }
        if (*s).cas64 != 200000 { return 3 }

        // 3. Message-Passing Release/Acquire litmus (100,000 rounds)
        let c_mp: own fn() -> u32 = move || worker_mp(dummy)
        let code_mp = ((&c_mp) as *u64)[0] as *u8
        hs[0] = spawn_worker(code_mp, &args[0])
        hs[1] = spawn_worker(code_mp, &args[1])
        WaitForSingleObject(hs[0], 0xFFFFFFFF)
        CloseHandle(hs[0])
        WaitForSingleObject(hs[1], 0xFFFFFFFF)
        CloseHandle(hs[1])
        if (*s).mp_bad != 0 { return 4 }

        // 4. Store-Buffering SeqCst litmus (50,000 synchronized rounds)
        s[0].sb_go = 0
        s[0].sb_done = 0
        s[0].sb_x = 0
        s[0].sb_y = 0
        let c_sb: own fn() -> u32 = move || worker_sb(dummy)
        let code_sb = ((&c_sb) as *u64)[0] as *u8
        hs[0] = spawn_worker(code_sb, &args[0])
        hs[1] = spawn_worker(code_sb, &args[1])
        var round: i64 = 1
        while round <= 50000 {
            s[0].sb_x = 0
            s[0].sb_y = 0
            s[0].sb_r1 = -1
            s[0].sb_r2 = -1
            atomic_i64_ptr_store(&(*s).sb_done, 0, ORDER_SEQ_CST())
            atomic_i64_ptr_store(&(*s).sb_go, round, ORDER_SEQ_CST())
            while atomic_i64_ptr_load(&(*s).sb_done, ORDER_SEQ_CST()) < 2 {
                spin_hint()
            }
            if (*s).sb_r1 == 0 and (*s).sb_r2 == 0 {
                (*s).sb_bad = (*s).sb_bad + 1
            }
            round += 1
        }
        atomic_i64_ptr_store(&(*s).sb_go, 50001, ORDER_SEQ_CST())
        WaitForSingleObject(hs[0], 0xFFFFFFFF)
        CloseHandle(hs[0])
        WaitForSingleObject(hs[1], 0xFFFFFFFF)
        CloseHandle(hs[1])
        if (*s).sb_bad != 0 { return 5 }

        pill_alloc_free(s as *mut u8, 256, 8)
    }
    return 0
}
`
	mtPath := filepath.Join(dir, "mt.pill")
	if err := os.WriteFile(mtPath, []byte(mtSrc), 0644); err != nil {
		t.Fatal(err)
	}
	winMt := filepath.Join(dir, "mt.exe")
	cmd = exec.Command(pillc, "build", mtPath, "-o", winMt)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win mt build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winMt).CombinedOutput(); err != nil {
		t.Fatalf("win mt stress/litmus failed: %v\n%s", err, string(out))
	}
}
