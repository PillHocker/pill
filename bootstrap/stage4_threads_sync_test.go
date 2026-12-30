package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStage4ThreadsAndSyncWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.core.os { * }
import std.string { * }
import std.sync.atomic { * }
import std.sync.channel { * }
import std.sync.mutex { * }
import std.sync.tls { * }
import std.thread { * }

struct PairVal {
    a: i64,
    b: i64,
}

struct DropCounter {
    flag: SharedAtomicI64,
}

impl DropCounter {
    @drop
    fn cleanup(sink self) {
        let _o = self.flag.fetch_add(1, ORDER_SEQ_CST())
    }
}

struct SharedLitmus {
    data: i64,
    flag: i64,
    ack: i64,
    bad: i64,
}

fn main() -> i32 {
    // 1. spawn/join returning struct + owned String
    let h1 = spawn(|| -> PairVal { return PairVal { a: 17, b: 25 } })
    let p1 = h1.join()
    if p1.a + p1.b != 42 { return 1 }

    let h_str = spawn(|| -> String { return String.from_bytes("hello-thread") })
    let s_out = h_str.join()
    if s_out.len() != 12 { return 2 }

    let main_tid = current_thread_id()
    let h_tid = spawn(move || -> u64 { return current_thread_id() })
    if h_tid.join() == main_tid { return 3 }

    // 2. Scoped threads borrowing caller slice + Mutex[T] 4-thread contention (4 x 25,000 = 100,000)
    let nums: [i64; 16] = [1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16]
    let nv = nums[0..16]
    let ssum = SharedAtomicI64.new(0)
    let cnt = Mutex[i64].new(0)
    scope(|s: sink Scope| {
        s.spawn(|| {
            var acc: i64 = 0
            for i in 0..8 { acc += nv[usize(i)] }
            let _o = ssum.fetch_add(acc, ORDER_ACQ_REL())
            var k: i64 = 0
            while k < 25000 {
                cnt.with_lock(|v: inout i64| { v += 1 })
                k += 1
            }
        })
        s.spawn(|| {
            var acc: i64 = 0
            for i in 8..16 { acc += nv[usize(i)] }
            let _o = ssum.fetch_add(acc, ORDER_ACQ_REL())
            var k: i64 = 0
            while k < 25000 {
                cnt.with_lock(|v: inout i64| { v += 1 })
                k += 1
            }
        })
        s.spawn(|| {
            var k: i64 = 0
            while k < 25000 {
                cnt.with_lock(|v: inout i64| { v += 1 })
                k += 1
            }
        })
        s.spawn(|| {
            var k: i64 = 0
            while k < 25000 {
                cnt.with_lock(|v: inout i64| { v += 1 })
                k += 1
            }
        })
    })
    if ssum.load(ORDER_ACQUIRE()) != 136 { return 4 }
    if cnt.with_lock_ret(|v: inout i64| -> i64 { return v }) != 100000 { return 5 }

    // 3. Condvar producer-consumer + timeout check
    let box_m = Mutex[i64].new(0)
    let cv = Condvar.new()
    let timed_out = cv.wait_while_timeout_ms(box_m, 15, |v: let i64| -> bool { return v == 0 })
    if timed_out { return 6 }
    let bm2 = box_m.share()
    let cv2 = cv.share()
    let p_cv = spawn(move || -> i64 {
        os_sleep_ms(10)
        bm2.with_lock(|v: inout i64| { v = 99 })
        cv2.notify_all()
        return 1
    })
    cv.wait_while(box_m, |v: let i64| -> bool { return v == 0 })
    let _pc = p_cv.join()
    if box_m.with_lock_ret(|v: inout i64| -> i64 { return v }) != 99 { return 7 }

    // 4. Once (8 racing threads -> runs strictly once)
    let once = Once.new()
    let once_cnt = SharedAtomicI64.new(0)
    scope(|s| {
        var wi: i64 = 0
        while wi < 8 {
            s.spawn(|| {
                once.call_once(|| {
                    os_sleep_ms(5)
                    let _o = once_cnt.fetch_add(1, ORDER_SEQ_CST())
                })
            })
            wi += 1
        }
    })
    if not once.is_completed() or once_cnt.load(ORDER_ACQUIRE()) != 1 { return 8 }

    // 5. TlsKey isolation across 4 concurrent threads
    let tls = TlsKey.new()
    tls.set(777)
    let tls_bad = SharedAtomicI64.new(0)
    scope(|s: sink Scope| {
        s.spawn(|| { tls.set(11); os_sleep_ms(5); if tls.get() != 11 { let _o = tls_bad.fetch_add(1, ORDER_RELAXED()) } })
        s.spawn(|| { tls.set(22); os_sleep_ms(5); if tls.get() != 22 { let _o = tls_bad.fetch_add(1, ORDER_RELAXED()) } })
        s.spawn(|| { tls.set(33); os_sleep_ms(5); if tls.get() != 33 { let _o = tls_bad.fetch_add(1, ORDER_RELAXED()) } })
        s.spawn(|| { tls.set(44); os_sleep_ms(5); if tls.get() != 44 { let _o = tls_bad.fetch_add(1, ORDER_RELAXED()) } })
    })
    if tls.get() != 777 or tls_bad.load(ORDER_ACQUIRE()) != 0 { return 9 }

    // 6. Arc[T] drops inner value strictly once when last clone exits
    let drops = SharedAtomicI64.new(0)
    {
        let a0 = Arc[DropCounter].new(DropCounter { flag: drops.share() })
        let a1 = a0.share()
        let a2 = a0.share()
        let j1 = spawn(move || -> i64 { return a1.strong_count() })
        let j2 = spawn(move || -> i64 { return a2.strong_count() })
        let _c1 = j1.join()
        let _c2 = j2.join()
        if drops.load(ORDER_ACQUIRE()) != 0 { return 10 }
    }
    if drops.load(ORDER_ACQUIRE()) != 1 { return 11 }

    // 7. Bounded MPMC Channel (4 producers x 200 items, 4 consumers -> exact sum)
    let cp = channel[i64](16)
    let recv_sum = SharedAtomicI64.new(0)
    let tx_a = cp.tx.clone_sender()
    let tx_b = cp.tx.clone_sender()
    let tx_c = cp.tx.clone_sender()
    let tx_d = cp.tx.clone_sender()
    let p_h0 = spawn(move || -> i64 { for i in 1..201 { let _ = tx_a.send(i64(i)) }; return 0 })
    let p_h1 = spawn(move || -> i64 { for i in 1..201 { let _ = tx_b.send(i64(i)) }; return 0 })
    let p_h2 = spawn(move || -> i64 { for i in 1..201 { let _ = tx_c.send(i64(i)) }; return 0 })
    let p_h3 = spawn(move || -> i64 { for i in 1..201 { let _ = tx_d.send(i64(i)) }; return 0 })
    let rx_a = cp.rx.clone_receiver()
    let rx_b = cp.rx.clone_receiver()
    let rx_c = cp.rx.clone_receiver()
    let rx_d = cp.rx.clone_receiver()
    let rs_a = recv_sum.share()
    let rs_b = recv_sum.share()
    let rs_c = recv_sum.share()
    let rs_d = recv_sum.share()
    let c0 = spawn(move || -> i64 { while true { match rx_a.recv() { Some(v) => { let _ = rs_a.fetch_add(v, ORDER_RELAXED()) } None => { break } } }; return 0 })
    let c1 = spawn(move || -> i64 { while true { match rx_b.recv() { Some(v) => { let _ = rs_b.fetch_add(v, ORDER_RELAXED()) } None => { break } } }; return 0 })
    let c2 = spawn(move || -> i64 { while true { match rx_c.recv() { Some(v) => { let _ = rs_c.fetch_add(v, ORDER_RELAXED()) } None => { break } } }; return 0 })
    let c3 = spawn(move || -> i64 { while true { match rx_d.recv() { Some(v) => { let _ = rs_d.fetch_add(v, ORDER_RELAXED()) } None => { break } } }; return 0 })
    let _p0 = p_h0.join()
    let _p1 = p_h1.join()
    let _p2 = p_h2.join()
    let _p3 = p_h3.join()
    cp.tx.close()
    let _x0 = c0.join()
    let _x1 = c1.join()
    let _x2 = c2.join()
    let _x3 = c3.join()
    // 4 * (200 * 201 / 2) = 80400
    if recv_sum.load(ORDER_ACQUIRE()) != 80400 { return 12 }

    // 8. select2 and select3 wake on non-first channels without spinning
    let s_ch1 = channel[i64](2)
    let s_ch2 = channel[i64](2)
    let s_ch3 = channel[i64](2)
    let s_tx3 = s_ch3.tx.clone_sender()
    let s_tx2 = s_ch2.tx.clone_sender()
    let s_tx1 = s_ch1.tx.clone_sender()
    let sender_sel = spawn(move || -> i64 {
        os_sleep_ms(10)
        let _ = s_tx3.send(333)
        os_sleep_ms(10)
        let _ = s_tx2.send(222)
        os_sleep_ms(10)
        let _ = s_tx1.send(111)
        return 0
    })
    match select3(s_ch1.rx, s_ch2.rx, s_ch3.rx) {
        Third(v) => { if v != 333 { return 13 } }
        _ => { return 14 }
    }
    match select2(s_ch1.rx, s_ch2.rx) {
        Second(v) => { if v != 222 { return 15 } }
        _ => { return 16 }
    }
    match select2(s_ch1.rx, s_ch2.rx) {
        First(v) => { if v != 111 { return 17 } }
        _ => { return 18 }
    }
    let _ss = sender_sel.join()

    // 9. Work-stealing ThreadPool (200 jobs) + parallel_for
    let pool = ThreadPool.new(4)
    let pool_sum = SharedAtomicI64.new(0)
    var ji: i64 = 1
    while ji <= 200 {
        let ps = pool_sum.share()
        let val = ji
        pool.execute(move || {
            let _o = ps.fetch_add(val, ORDER_RELAXED())
        })
        ji += 1
    }
    pool.shutdown()
    if pool_sum.load(ORDER_ACQUIRE()) != 20100 { return 19 }

    let pf_sum = SharedAtomicI64.new(0)
    parallel_for(1, 501, 4, |k: i64| {
        let _o = pf_sum.fetch_add(k, ORDER_RELAXED())
    })
    if pf_sum.load(ORDER_ACQUIRE()) != 125250 { return 20 }

    // 10. MP Release/Acquire litmus (1,000,000 rounds)
    let mp_data = SharedAtomicI64.new(0)
    let mp_flag = SharedAtomicI64.new(0)
    let mp_ack = SharedAtomicI64.new(0)
    let mp_bad = SharedAtomicI64.new(0)
    scope(|s: sink Scope| {
        s.spawn(|| {
            var i: i64 = 1
            while i <= 1000000 {
                mp_data.store(i * 7 + 3, ORDER_RELAXED())
                mp_flag.store(i, ORDER_RELEASE())
                while mp_ack.load(ORDER_ACQUIRE()) < i { spin_hint() }
                i += 1
            }
        })
        s.spawn(|| {
            var i: i64 = 1
            while i <= 1000000 {
                while mp_flag.load(ORDER_ACQUIRE()) < i { spin_hint() }
                if mp_data.load(ORDER_RELAXED()) != i * 7 + 3 {
                    let _ = mp_bad.fetch_add(1, ORDER_RELAXED())
                }
                mp_ack.store(i, ORDER_RELEASE())
                i += 1
            }
        })
    })
    if mp_bad.load(ORDER_ACQUIRE()) != 0 { return 21 }

    // 11. SB SeqCst litmus (200,000 rounds)
    let sb_x = SharedAtomicI64.new(0)
    let sb_y = SharedAtomicI64.new(0)
    let sb_r1 = SharedAtomicI64.new(-1)
    let sb_r2 = SharedAtomicI64.new(-1)
    let sb_go = SharedAtomicI64.new(0)
    let sb_done = SharedAtomicI64.new(0)
    let sb_bad = SharedAtomicI64.new(0)
    scope(|s: sink Scope| {
        s.spawn(|| {
            var i: i64 = 1
            while i <= 200000 {
                while sb_go.load(ORDER_ACQUIRE()) != i { spin_hint() }
                sb_x.store(1, ORDER_SEQ_CST())
                sb_r1.store(sb_y.load(ORDER_SEQ_CST()), ORDER_RELAXED())
                let _ = sb_done.fetch_add(1, ORDER_SEQ_CST())
                while sb_go.load(ORDER_ACQUIRE()) == i { spin_hint() }
                i += 1
            }
        })
        s.spawn(|| {
            var i: i64 = 1
            while i <= 200000 {
                while sb_go.load(ORDER_ACQUIRE()) != i { spin_hint() }
                sb_y.store(1, ORDER_SEQ_CST())
                sb_r2.store(sb_x.load(ORDER_SEQ_CST()), ORDER_RELAXED())
                let _ = sb_done.fetch_add(1, ORDER_SEQ_CST())
                while sb_go.load(ORDER_ACQUIRE()) == i { spin_hint() }
                i += 1
            }
        })
        var round: i64 = 1
        while round <= 200000 {
            sb_x.store(0, ORDER_SEQ_CST())
            sb_y.store(0, ORDER_SEQ_CST())
            sb_r1.store(-1, ORDER_RELAXED())
            sb_r2.store(-1, ORDER_RELAXED())
            sb_done.store(0, ORDER_SEQ_CST())
            sb_go.store(round, ORDER_SEQ_CST())
            while sb_done.load(ORDER_SEQ_CST()) < 2 { spin_hint() }
            if sb_r1.load(ORDER_RELAXED()) == 0 and sb_r2.load(ORDER_RELAXED()) == 0 {
                let _ = sb_bad.fetch_add(1, ORDER_RELAXED())
            }
            round += 1
        }
        sb_go.store(200001, ORDER_SEQ_CST())
    })
    if sb_bad.load(ORDER_ACQUIRE()) != 0 { return 22 }

    return 0
}
`
	srcPath := filepath.Join(dir, "s4_threads.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	// Windows MIR
	winExe := filepath.Join(dir, "s4_threads.exe")
	cmd := exec.Command(pillc, "build", srcPath, "-o", winExe)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winExe).CombinedOutput(); err != nil {
		t.Fatalf("win run failed: %v\n%s", err, string(out))
	}

	// Windows --check-memory
	winChk := filepath.Join(dir, "s4_threads_chk.exe")
	cmd = exec.Command(pillc, "build", "--check-memory", srcPath, "-o", winChk)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win check-memory build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winChk).CombinedOutput(); err != nil {
		t.Fatalf("win check-memory run failed: %v\n%s", err, string(out))
	}

	// Linux ELF64 + stack guard-page verification
	if _, err := exec.LookPath("wsl"); err == nil {
		linBin := filepath.Join(dir, "s4_threads_lin")
		cmd = exec.Command(pillc, "build", "--target=linux", srcPath, "-o", linBin)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("linux build failed: %v\n%s", err, string(out))
		}
		if rc, out := runLinuxElfResolved(t, linBin); rc != 0 {
			t.Fatalf("linux run exited %d (out: %s)", rc, out)
		}

		// Verify Linux thread stack has a real PROT_NONE (---p) guard page via recursive overflow -> SIGSEGV (139)
		gpSrc := `
import std.thread { * }

fn blow_stack(n: i64) -> i64 {
    var pad: [u8; 4096] = [0; 4096]
    pad[0] = u8(n & 255)
    if n <= 0 { return i64(pad[0]) }
    return blow_stack(n - 1) + i64(pad[0])
}

fn main() -> i32 {
    let h = spawn(|| -> i64 { return blow_stack(1000) })
    let _r = h.join()
    return 0
}
`
		gpPath := filepath.Join(dir, "guard_page.pill")
		if err := os.WriteFile(gpPath, []byte(gpSrc), 0644); err != nil {
			t.Fatal(err)
		}
		gpBin := filepath.Join(dir, "guard_page")
		cmd = exec.Command(pillc, "build", "--target=linux", gpPath, "-o", gpBin)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("guard_page build failed: %v\n%s", err, string(out))
		}
		if rc, out := runLinuxElfResolved(t, gpBin); rc != 139 {
			t.Fatalf("expected SIGSEGV (139) hitting Linux thread stack guard page, got %d (out: %s)", rc, out)
		}
	} else {
		t.Log("WSL unavailable; skipping Linux thread & guard-page checks")
	}
}

func TestStage4ExternNarrowReturnWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	// Part 1: raw os_mutex_try_lock (tests narrow u8 extern "C" return extension on both MIR and --ast)
	rawSrc := `
import std.sync.os_sync { * }

fn main() -> i32 {
    let m = os_mutex_new()
    os_mutex_lock(m)
    var i: i64 = 0
    while i < 100 {
        if os_mutex_try_lock(m) {
            os_mutex_unlock(m)
            os_mutex_free(m)
            return 1
        }
        i += 1
    }
    os_mutex_unlock(m)
    if not os_mutex_try_lock(m) {
        os_mutex_free(m)
        return 2
    }
    os_mutex_unlock(m)
    os_mutex_free(m)
    return 0
}
`
	rawPath := filepath.Join(dir, "raw_trylock.pill")
	if err := os.WriteFile(rawPath, []byte(rawSrc), 0644); err != nil {
		t.Fatal(err)
	}

	winRaw := filepath.Join(dir, "raw_trylock.exe")
	cmd := exec.Command(pillc, "build", rawPath, "-o", winRaw)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win MIR build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winRaw).CombinedOutput(); err != nil {
		t.Fatalf("win MIR run failed: %v\n%s", err, string(out))
	}

	winRawChk := filepath.Join(dir, "raw_trylock_chk.exe")
	cmd = exec.Command(pillc, "build", "--check-memory", rawPath, "-o", winRawChk)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win --check-memory build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winRawChk).CombinedOutput(); err != nil {
		t.Fatalf("win --check-memory run failed: %v\n%s", err, string(out))
	}

	winRawAst := filepath.Join(dir, "raw_trylock_ast.exe")
	cmd = exec.Command(pillc, "build", "--ast", rawPath, "-o", winRawAst)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win --ast build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winRawAst).CombinedOutput(); err != nil {
		t.Fatalf("win --ast run failed: %v\n%s", err, string(out))
	}

	// Part 2: Mutex.try_with_lock returns false while held by another thread, true once unlocked
	mtxSrc := `
import std.core.os { * }
import std.sync.atomic { * }
import std.sync.mutex { * }
import std.thread { * }

fn main() -> i32 {
    let m = Mutex[i64].new(0)
    let locked = SharedAtomicI64.new(0)
    let release = SharedAtomicI64.new(0)

    let m_h = m.share()
    let l_h = locked.share()
    let r_h = release.share()
    let holder = spawn(move || -> i64 {
        m_h.with_lock(|v: inout i64| {
            v = 10
            l_h.store(1, ORDER_RELEASE())
            while r_h.load(ORDER_ACQUIRE()) == 0 {
                spin_hint()
            }
            v = 42
        })
        return 0
    })

    while locked.load(ORDER_ACQUIRE()) == 0 {
        spin_hint()
    }
    var i: i64 = 0
    var got_early = false
    while i < 100 {
        if m.try_with_lock(|v: inout i64| { v += 1 }) {
            got_early = true
            break
        }
        i += 1
    }
    release.store(1, ORDER_RELEASE())
    let _j = holder.join()
    if got_early {
        return 3
    }

    if not m.try_with_lock(|v: inout i64| { v += 1 }) {
        return 4
    }
    if m.with_lock_ret(|v: inout i64| -> i64 { return v }) != 43 {
        return 5
    }
    return 0
}
`
	mtxPath := filepath.Join(dir, "mtx_trylock.pill")
	if err := os.WriteFile(mtxPath, []byte(mtxSrc), 0644); err != nil {
		t.Fatal(err)
	}

	winMtx := filepath.Join(dir, "mtx_trylock.exe")
	cmd = exec.Command(pillc, "build", mtxPath, "-o", winMtx)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win mtx build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winMtx).CombinedOutput(); err != nil {
		t.Fatalf("win mtx run failed: %v\n%s", err, string(out))
	}

	winMtxChk := filepath.Join(dir, "mtx_trylock_chk.exe")
	cmd = exec.Command(pillc, "build", "--check-memory", mtxPath, "-o", winMtxChk)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win mtx --check-memory build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winMtxChk).CombinedOutput(); err != nil {
		t.Fatalf("win mtx --check-memory run failed: %v\n%s", err, string(out))
	}

	if _, err := exec.LookPath("wsl"); err == nil {
		linRaw := filepath.Join(dir, "raw_trylock_lin")
		cmd = exec.Command(pillc, "build", "--target=linux", rawPath, "-o", linRaw)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("linux raw build failed: %v\n%s", err, string(out))
		}
		if rc, out := runLinuxElfResolved(t, linRaw); rc != 0 {
			t.Fatalf("linux raw run exited %d (out: %s)", rc, out)
		}

		linMtx := filepath.Join(dir, "mtx_trylock_lin")
		cmd = exec.Command(pillc, "build", "--target=linux", mtxPath, "-o", linMtx)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("linux mtx build failed: %v\n%s", err, string(out))
		}
		if rc, out := runLinuxElfResolved(t, linMtx); rc != 0 {
			t.Fatalf("linux mtx run exited %d (out: %s)", rc, out)
		}
	} else {
		t.Log("WSL unavailable; skipping Linux narrow-return checks")
	}
}

func TestStage4DataRaceRejection20Programs(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "01_borrowing_closure_to_spawn",
			src:  "import std.thread { * }\nfn main() -> i32 {\n    let x: i64 = 1\n    let h = spawn(|| -> i64 { return x })\n    let _r = h.join()\n    return 0\n}\n",
			want: "Send",
		},
		{
			name: "02_mut_ptr_to_spawn",
			src:  "import std.thread { * }\nfn main() -> i32 {\n    var x: i64 = 1\n    let p: *mut i64 = unsafe { &x }\n    let h = spawn(move || -> i64 { unsafe { *p = 2 }; return 0 })\n    let _r = h.join()\n    return 0\n}\n",
			want: "Send",
		},
		{
			name: "03_const_ptr_to_spawn",
			src:  "import std.thread { * }\nfn main() -> i32 {\n    let x: i64 = 1\n    let p: *i64 = unsafe { &x }\n    let h = spawn(move || -> i64 { return unsafe { *p } })\n    let _r = h.join()\n    return 0\n}\n",
			want: "Send",
		},
		{
			name: "04_slice_to_spawn",
			src:  "import std.thread { * }\nfn main() -> i32 {\n    let arr: [i64; 4] = [1, 2, 3, 4]\n    let sl = arr[0..4]\n    let h = spawn(move || -> i64 { return sl[0] })\n    let _r = h.join()\n    return 0\n}\n",
			want: "Send",
		},
		{
			name: "05_no_send_struct_to_spawn",
			src:  "import std.thread { * }\n@no_send\nstruct LocalOnly { v: i64 }\nfn main() -> i32 {\n    let lo = LocalOnly { v: 1 }\n    let h = spawn(move || -> i64 { return lo.v })\n    let _r = h.join()\n    return 0\n}\n",
			want: "Send",
		},
		{
			name: "06_struct_containing_no_send",
			src:  "import std.thread { * }\n@no_send\nstruct LocalOnly { v: i64 }\nstruct Wrap { inner: LocalOnly }\nfn main() -> i32 {\n    let w = Wrap { inner: LocalOnly { v: 1 } }\n    let h = spawn(move || -> i64 { return w.inner.v })\n    let _r = h.join()\n    return 0\n}\n",
			want: "Send",
		},
		{
			name: "07_struct_containing_mut_ptr",
			src:  "import std.thread { * }\nstruct PtrWrap { p: *mut i64 }\nfn main() -> i32 {\n    var x: i64 = 1\n    let w = PtrWrap { p: unsafe { &x } }\n    let h = spawn(move || -> i64 { return unsafe { *w.p } })\n    let _r = h.join()\n    return 0\n}\n",
			want: "Send",
		},
		{
			name: "08_enum_containing_mut_ptr",
			src:  "import std.thread { * }\nenum BadEnum { Ptr(*mut i64), Empty }\nfn main() -> i32 {\n    var x: i64 = 1\n    let e = BadEnum.Ptr(unsafe { &x })\n    let h = spawn(move || -> i64 { match e { BadEnum.Ptr(p) => { return unsafe { *p } } BadEnum.Empty => { return 0 } } })\n    let _r = h.join()\n    return 0\n}\n",
			want: "Send",
		},
		{
			name: "09_array_of_no_send",
			src:  "import std.thread { * }\n@no_send\nstruct LocalOnly { v: i64 }\nfn main() -> i32 {\n    let arr: [LocalOnly; 2] = [LocalOnly { v: 1 }, LocalOnly { v: 2 }]\n    let h = spawn(move || -> i64 { return arr[0].v })\n    let _r = h.join()\n    return 0\n}\n",
			want: "Send",
		},
		{
			name: "10_vec_of_mut_ptr",
			src:  "import std.thread { * }\nimport std.vec { * }\nfn main() -> i32 {\n    var v = Vec[*mut i64].new()\n    let h = spawn(move || -> usize { return v.len() })\n    let _r = h.join()\n    return 0\n}\n",
			want: "Send",
		},
		{
			name: "11_indirect_non_send_closure_var",
			src:  "import std.thread { * }\nfn main() -> i32 {\n    var x: i64 = 1\n    let p: *mut i64 = unsafe { &x }\n    let f = move || -> i64 { return unsafe { *p } }\n    let h = spawn(f)\n    let _r = h.join()\n    return 0\n}\n",
			want: "Send",
		},
		{
			name: "12_explicit_own_fn_without_send_effect",
			src:  "import std.thread { * }\nfn main() -> i32 {\n    let x: i64 = 1\n    let f: own fn() -> i64 = move || -> i64 { return x }\n    let h = spawn(f)\n    let _r = h.join()\n    return 0\n}\n",
			want: "Send",
		},
		{
			name: "13_scope_direct_mutation",
			src:  "import std.thread { * }\nfn main() -> i32 {\n    var x: i64 = 0\n    scope(|s: sink Scope| {\n        s.spawn(|| { x = 1 })\n    })\n    return 0\n}\n",
			want: "mutate",
		},
		{
			name: "14_scope_inout_mutation",
			src:  "import std.thread { * }\nfn bump(v: inout i64) { v += 1 }\nfn main() -> i32 {\n    var x: i64 = 0\n    scope(|s: sink Scope| {\n        s.spawn(|| { bump(inout x) })\n    })\n    return 0\n}\n",
			want: "mutate",
		},
		{
			name: "15_scope_array_element_mutation",
			src:  "import std.thread { * }\nfn main() -> i32 {\n    var arr: [i64; 4] = [0; 4]\n    scope(|s: sink Scope| {\n        s.spawn(|| { arr[0] = 9 })\n    })\n    return 0\n}\n",
			want: "mutate",
		},
		{
			name: "16_no_sync_struct_in_scope",
			src:  "import std.thread { * }\n@no_sync\nstruct CellLike { v: i64 }\nfn main() -> i32 {\n    let c = CellLike { v: 1 }\n    scope(|s: sink Scope| {\n        s.spawn(|| { let _y = c.v })\n    })\n    return 0\n}\n",
			want: "Sync",
		},
		{
			name: "17_struct_containing_no_sync_in_scope",
			src:  "import std.thread { * }\n@no_sync\nstruct CellLike { v: i64 }\nstruct Holder { c: CellLike }\nfn main() -> i32 {\n    let h = Holder { c: CellLike { v: 1 } }\n    scope(|s: sink Scope| {\n        s.spawn(|| { let _y = h.c.v })\n    })\n    return 0\n}\n",
			want: "Sync",
		},
		{
			name: "18_live_borrow_mutation_after_scope_spawn",
			src:  "import std.thread { * }\nfn main() -> i32 {\n    var x: i64 = 0\n    scope(|s: sink Scope| {\n        s.spawn(|| { let _y = x })\n        x = 5\n    })\n    return 0\n}\n",
			want: "borrowed by an active scoped thread",
		},
		{
			name: "19_channel_and_mutex_of_non_send",
			src:  "import std.sync.channel { * }\n@no_send\nstruct LocalOnly { v: i64 }\nfn main() -> i32 {\n    let _p = channel[LocalOnly](2)\n    return 0\n}\n",
			want: "Send",
		},
		{
			name: "20_use_after_move_into_spawn_and_arc_non_sync",
			src:  "import std.sync.mutex { * }\n@no_sync\nstruct CellLike { v: i64 }\nfn main() -> i32 {\n    let _a = Arc[CellLike].new(CellLike { v: 1 })\n    return 0\n}\n",
			want: "Sync",
		},
		{
			name: "21_scope_borrows_inner_local_declared_after_scope",
			src:  "import std.thread { * }\nfn main() -> i32 {\n    scope(|s: sink Scope| {\n        let inner: i64 = 1\n        s.spawn(|| { let _y = inner })\n    })\n    return 0\n}\n",
			want: "declared after the Scope",
		},
	}

	for _, tc := range cases {
		p := filepath.Join(dir, tc.name+".pill")
		if err := os.WriteFile(p, []byte(tc.src), 0644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(pillc, "check", p)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		text := string(out)
		if err == nil {
			t.Fatalf("case %s unexpectedly compiled without error!", tc.name)
		}
		if !strings.Contains(strings.ToLower(text), strings.ToLower(tc.want)) {
			t.Fatalf("case %s failed for unexpected reason (want substring %q):\n%s", tc.name, tc.want, text)
		}
	}
}
