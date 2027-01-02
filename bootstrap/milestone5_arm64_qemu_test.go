package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runArm64QemuBinary(t *testing.T, pillc string, repoRoot string, name string, src string) {
	t.Helper()
	if !wslAvailable() {
		t.Skipf("WSL unavailable for ARM64 qemu run of %s", name)
	}
	if err := exec.Command("wsl", "which", "qemu-aarch64").Run(); err != nil {
		t.Skipf("qemu-aarch64 not installed in WSL for %s", name)
	}
	dir := t.TempDir()
	srcPath := filepath.Join(dir, name+".pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	armBin := filepath.Join(dir, name+"_arm64")
	cmd := exec.Command(pillc, "build", "--target=arm64-linux", srcPath, "-o", armBin)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("arm64 build %s failed: %v\n%s", name, err, out)
	}
	wslPathBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(armBin, "\\", "/")).Output()
	if err != nil {
		t.Fatalf("wslpath %s failed: %v", name, err)
	}
	wslBin := strings.TrimSpace(string(wslPathBytes))
	script := `f=$(mktemp)
cp '` + wslBin + `' "$f"
chmod +x "$f"
set +e
qemu-aarch64 "$f"
rc=$?
rm -f "$f"
echo "RC=$rc"
`
	rcmd := exec.Command("wsl", "bash", "-s")
	rcmd.Stdin = strings.NewReader(script)
	out, err := rcmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "RC=0" {
		t.Fatalf("arm64 qemu %s failed: err=%v out=%q", name, err, string(out))
	}
}

func TestMilestone5DbAndCryptoArm64Qemu(t *testing.T) {
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	pillc := filepath.Join(os.TempDir(), "pillc_m5c.exe")
	if _, err := os.Stat(pillc); err != nil {
		pillc = buildCompilerBinary(t)
	}

	// 1. Crypto suite + self-signed Ed25519 X.509v3 DER + full SQL engine (verifying x86-64 JIT guard off on ARM64)
	cryptoSqlSrc := `import std.crypto.crc32c { crc32c_bytes, crc32c_mask }
import std.crypto.sha512 { sha512_digest }
import std.crypto.poly1305 { chacha20_poly1305_seal, chacha20_poly1305_open }
import std.crypto.hkdf { sha256_bytes, tls13_hkdf_expand_label }
import std.crypto.x25519 { x25519_basepoint, x25519 }
import std.crypto.ed25519 { ed25519_public_key, ed25519_sign, ed25519_verify }
import std.net.tls13.x509 { tls13_build_self_signed_ed25519_cert }
import std.db.metrics { metrics_new, metrics_get, MET_INDEX_LOOKUPS }
import std.db.sql.catalog { sql_engine_new }
import std.db.query.jit_mem { jit_arch_is_x86_64 }
import std.db.query.exec_interp { sql_exec }

fn main() -> i32 {
    // JIT guard must detect EM_AARCH64 (0xB7) and return false
    if jit_arch_is_x86_64() { return 1 }

    // CRC32C("123456789") = 0xE3069283
    let c = crc32c_bytes("123456789".ptr, 9)
    if c != 0xE3069283 or crc32c_mask(c) == 0 { return 2 }

    // SHA-256("") first byte 0xE3, SHA-512("") first byte 0xCF
    var h32: [u8; 32] = [0; 32]
    sha256_bytes("", (&h32[0]) as *mut u8)
    if h32[0] != 0xE3 { return 3 }
    var h64: [u8; 64] = [0; 64]
    sha512_digest("", (&h64[0]) as *mut u8)
    if h64[0] != 0xCF or h64[63] != 0x3E { return 4 }

    // ChaCha20-Poly1305 seal/open + tamper reject
    var key: [u8; 32] = [0x11; 32]
    var nonce: [u8; 12] = [0x22; 12]
    var aad: [u8; 4] = [1, 2, 3, 4]
    let msg = "arm64-aead-ok"
    var ct: [u8; 32] = [0; 32]
    var pt: [u8; 32] = [0; 32]
    var tag: [u8; 16] = [0; 16]
    chacha20_poly1305_seal((&key[0]) as *u8, (&nonce[0]) as *u8, (&aad[0]) as *u8, 4, msg.ptr, msg.len, (&ct[0]) as *mut u8, (&tag[0]) as *mut u8)
    if not chacha20_poly1305_open((&key[0]) as *u8, (&nonce[0]) as *u8, (&aad[0]) as *u8, 4, (&ct[0]) as *u8, msg.len, (&tag[0]) as *u8, (&pt[0]) as *mut u8) { return 5 }
    tag[0] = tag[0] ^ 1
    if chacha20_poly1305_open((&key[0]) as *u8, (&nonce[0]) as *u8, (&aad[0]) as *u8, 4, (&ct[0]) as *u8, msg.len, (&tag[0]) as *u8, (&pt[0]) as *mut u8) { return 6 }

    // HKDF-Expand-Label
    var k16: [u8; 16] = [0; 16]
    tls13_hkdf_expand_label((&key[0]) as *u8, "key", "", (&k16[0]) as *mut u8, 16)

    // X25519 Alice-Bob DH
    var ask: [u8; 32] = [0x33; 32]
    var bsk: [u8; 32] = [0x44; 32]
    var apk: [u8; 32] = [0; 32]
    var bpk: [u8; 32] = [0; 32]
    var ss1: [u8; 32] = [0; 32]
    var ss2: [u8; 32] = [0; 32]
    x25519_basepoint((&ask[0]) as *u8, (&apk[0]) as *mut u8)
    x25519_basepoint((&bsk[0]) as *u8, (&bpk[0]) as *mut u8)
    x25519((&ask[0]) as *u8, (&bpk[0]) as *u8, (&ss1[0]) as *mut u8)
    x25519((&bsk[0]) as *u8, (&apk[0]) as *u8, (&ss2[0]) as *mut u8)
    var i: usize = 0
    while i < 32 { if ss1[i] != ss2[i] { return 7 }; i += 1 }

    // Ed25519 sign/verify + self-signed DER cert
    var seed: [u8; 32] = [0x55; 32]
    var pubk: [u8; 32] = [0; 32]
    var sig: [u8; 64] = [0; 64]
    ed25519_public_key((&seed[0]) as *u8, (&pubk[0]) as *mut u8)
    ed25519_sign((&seed[0]) as *u8, "pill-arm64", (&sig[0]) as *mut u8)
    if not ed25519_verify((&pubk[0]) as *u8, "pill-arm64", (&sig[0]) as *u8) { return 8 }
    sig[0] = sig[0] ^ 1
    if ed25519_verify((&pubk[0]) as *u8, "pill-arm64", (&sig[0]) as *u8) { return 9 }
    var der: [u8; 512] = [0; 512]
    let dlen = tls13_build_self_signed_ed25519_cert((&seed[0]) as *u8, (&der[0]) as *mut u8, 512)
    if dlen < 200 or der[0] != 0x30 or der[1] != 0x82 { return 10 }

    // Full SQL engine (interpreter fallback verified: last_jit_used == false)
    var metrics = metrics_new()
    var eng = sql_engine_new(metrics.handle())
    let _c1 = sql_exec(inout eng, "CREATE TABLE docs (id INT, author TEXT)")
    let _i1 = sql_exec(inout eng, "INSERT INTO docs VALUES (1, 'O''Brien')")
    let _i2 = sql_exec(inout eng, "INSERT INTO docs VALUES (2, NULL)")
    let _ix = sql_exec(inout eng, "CREATE INDEX idx_docs_a ON docs (author)")
    let lk0 = metrics_get(metrics.handle(), MET_INDEX_LOOKUPS)
    let r1 = sql_exec(inout eng, "SELECT id FROM docs WHERE author = 'o''brien'")
    unsafe {
        if r1.is_error or r1.last_jit_used or r1.row_count != 1 or r1.rows[0].int_val != 1 { return 11 }
    }
    if metrics_get(metrics.handle(), MET_INDEX_LOOKUPS) != lk0 + 1 { return 12 }

    let r_3vl = sql_exec(inout eng, "SELECT COUNT(*) FROM docs WHERE NOT (id = 1)")
    unsafe {
        if r_3vl.is_error or r_3vl.rows[0].int_val != 1 { return 13 }
    }

    let _jl = sql_exec(inout eng, "CREATE TABLE jl (id INT)")
    let _jl1 = sql_exec(inout eng, "INSERT INTO jl VALUES (1)")
    let _jl2 = sql_exec(inout eng, "INSERT INTO jl VALUES (2)")
    let _jr = sql_exec(inout eng, "CREATE TABLE jr (id INT, v INT)")
    let _jr1 = sql_exec(inout eng, "INSERT INTO jr VALUES (2, 200)")
    let _jr2 = sql_exec(inout eng, "INSERT INTO jr VALUES (3, 300)")
    let r_fj = sql_exec(inout eng, "SELECT jl.id, jr.v FROM jl FULL OUTER JOIN jr ON jl.id = jr.id")
    if r_fj.is_error or r_fj.row_count != 3 { return 14 }

    let _ht = sql_exec(inout eng, "CREATE TABLE hvt (g INT, v INT)")
    let _h1 = sql_exec(inout eng, "INSERT INTO hvt VALUES (1, 10)")
    let _h2 = sql_exec(inout eng, "INSERT INTO hvt VALUES (1, 20)")
    let _h3 = sql_exec(inout eng, "INSERT INTO hvt VALUES (3, 40)")
    let _h4 = sql_exec(inout eng, "INSERT INTO hvt VALUES (3, 50)")
    let r_hv = sql_exec(inout eng, "SELECT g, SUM(v) FROM hvt GROUP BY g HAVING COUNT(*) >= 2 AND SUM(v) > 50")
    unsafe {
        if r_hv.is_error or r_hv.row_count != 1 or r_hv.rows[0].int_val != 3 or r_hv.rows[1].int_val != 90 { return 15 }
    }

    let _jr3 = sql_exec(inout eng, "INSERT INTO jr VALUES (1, 111)")
    let r_csq = sql_exec(inout eng, "SELECT id FROM jl WHERE id = (SELECT COUNT(*) FROM jr WHERE jr.id = jl.id)")
    unsafe {
        if r_csq.is_error or r_csq.row_count != 1 or r_csq.rows[0].int_val != 1 { return 16 }
    }

    let _b = sql_exec(inout eng, "BEGIN")
    let _u = sql_exec(inout eng, "INSERT INTO hvt VALUES (9, 999)")
    let _rb = sql_exec(inout eng, "ROLLBACK")
    let r_rb = sql_exec(inout eng, "SELECT COUNT(*) FROM hvt")
    unsafe {
        if r_rb.is_error or r_rb.rows[0].int_val != 4 { return 17 }
    }
    return 0
}
`
	runArm64QemuBinary(t, pillc, repoRoot, "m5_arm64_crypto_sql", cryptoSqlSrc)

	// 2. Single-thread MVCC + Raft Pre-Vote + 600-KV streaming snapshot + 3x3 MultiRaftNode DST
	mvccRaftSrc := `import std.io.block { BlockDevice, io_is_ok }
import std.net.effect_net { Network }
import std.sim.disk { FaultSimDevice, fault_config_none, sim_disk_init, sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages }
import std.sim.net { NetFaultConfig, FaultSimNetwork, SimPacket, sim_net_new, sim_net_set_node, sim_net_advance_ms, sim_net_partition_node, sim_net_heal_all, sim_net_pop_due, sim_packet_free, sim_net_send, sim_net_now_ms, sim_net_random_u64 }
import std.db.metrics { metrics_new, metrics_handle_none }
import std.db.mvcc.tx { MvccStore, TxMode, CommitResult, mvcc_new, mvcc_live_count, mvcc_tx_begin, mvcc_tx_put, mvcc_tx_get, mvcc_tx_commit, mvcc_tx_rollback }
import std.db.raft.wire { RAFT_OP_PUT }
import std.db.raft.node { RaftNode, RAFT_LEADER, raft_node_new, raft_tick, raft_propose, raft_handle_msg, raft_maybe_compact }
import std.db.raft.multi_group { MultiRaftNode, multi_raft_new, multi_raft_free, multi_raft_add_group, multi_raft_handle_msg, multi_raft_tick_all, multi_raft_propose, multi_raft_is_leader }

fn is_ok_commit(r: CommitResult) -> bool {
    match r {
        CommitResult.Ok(_ts) => true,
        CommitResult.Conflict => false,
        CommitResult.IoErr => false,
    }
}

fn is_conflict(r: CommitResult) -> bool {
    match r {
        CommitResult.Ok(_ts) => false,
        CommitResult.Conflict => true,
        CommitResult.IoErr => false,
    }
}

fn pump3(nid: u64, nodes: inout [RaftNode; 3], ticks: i32) / BlockDevice + Network {
    var t: i32 = 0
    while t < ticks {
        sim_net_advance_ms(nid, 20)
        var pkt = SimPacket { from_node: 0, to_node: 0, deliver_at_ms: 0, seq: 0, data: unsafe { 0 as *mut u8 }, len: 0 }
        while sim_net_pop_due(nid, inout pkt) {
            if pkt.to_node < 3 {
                sim_net_set_node(nid, pkt.to_node)
                raft_handle_msg(inout nodes[usize(pkt.to_node)], pkt.data as *u8, pkt.len)
            }
            sim_packet_free(inout pkt)
        }
        var i: u32 = 0
        while i < 3 { sim_net_set_node(nid, i); raft_tick(inout nodes[usize(i)]); i += 1 }
        t += 1
    }
}

fn main() -> i32 {
    // MVCC FCW conflict test
    var met = metrics_new()
    var ms = mvcc_new(64, met.handle())
    var t0 = mvcc_tx_begin(ms.handle(), TxMode.ReadWrite)
    if not io_is_ok(mvcc_tx_put(inout t0, 1, 10)) { return 1 }
    if not is_ok_commit(mvcc_tx_commit(inout t0)) { return 2 }
    var t1 = mvcc_tx_begin(ms.handle(), TxMode.ReadWrite)
    var t2 = mvcc_tx_begin(ms.handle(), TxMode.ReadWrite)
    let _p1 = mvcc_tx_put(inout t1, 1, 20)
    let _p2 = mvcc_tx_put(inout t2, 1, 30)
    if not is_ok_commit(mvcc_tx_commit(inout t1)) { return 3 }
    if not is_conflict(mvcc_tx_commit(inout t2)) { return 4 }

    // 600-KV streaming chunked InstallSnapshot on ARM64
    let ncfg = NetFaultConfig { drop_ppm: 0, dup_ppm: 0, reorder_ppm: 0, min_latency_ms: 1, max_latency_ms: 2 }
    var net = sim_net_new(99, 3, ncfg)
    let nid = net.handle()
    var disks: [FaultSimDevice; 3] = [
        sim_disk_init(11, fault_config_none()),
        sim_disk_init(22, fault_config_none()),
        sim_disk_init(33, fault_config_none()),
    ]
    var stores: [MvccStore; 3] = [
        mvcc_new(1024, metrics_handle_none()),
        mvcc_new(1024, metrics_handle_none()),
        mvcc_new(1024, metrics_handle_none()),
    ]
    var nodes: [RaftNode; 3] = [
        raft_node_new(0, 3, 256, disks[0].handle(), nid, stores[0].handle(), metrics_handle_none()),
        raft_node_new(1, 3, 256, disks[1].handle(), nid, stores[1].handle(), metrics_handle_none()),
        raft_node_new(2, 3, 256, disks[2].handle(), nid, stores[2].handle(), metrics_handle_none()),
    ]
    var rc: i32 = 0
    let _p = ply BlockDevice(sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages) {
        ply Network(sim_net_send, sim_net_now_ms, sim_net_random_u64) {
            pump3(nid, inout nodes, 40)
            var ldr: i32 = -1
            var i: i32 = 0
            while i < 3 { if nodes[usize(i)].role == RAFT_LEADER { ldr = i }; i += 1 }
            if ldr < 0 { rc = 5 }
            else {
                let l = usize(ldr)
                let iso = (l + 1) % 3
                let stable_term = nodes[l].current_term
                sim_net_partition_node(nid, u32(iso))
                pump3(nid, inout nodes, 30)
                if nodes[iso].current_term != stable_term { rc = 6 }
                else {
                    var k: u64 = 1
                    while k <= 600 {
                        sim_net_set_node(nid, u32(l))
                        let _pi = raft_propose(inout nodes[l], RAFT_OP_PUT, k, k * 5)
                        if (k % 12) == 0 { pump3(nid, inout nodes, 4) }
                        k += 1
                    }
                    pump3(nid, inout nodes, 30)
                    nodes[l].compact_threshold = 1
                    if not raft_maybe_compact(inout nodes[l]) { rc = 7 }
                    else {
                        sim_net_heal_all(nid)
                        pump3(nid, inout nodes, 40)
                        if mvcc_live_count(stores[iso].handle()) != 600 { rc = 8 }
                        else {
                            var tr = mvcc_tx_begin(stores[iso].handle(), TxMode.ReadOnly)
                            var gv: u64 = 0
                            let ok = mvcc_tx_get(inout tr, 600, inout gv) and gv == 3000
                            mvcc_tx_rollback(inout tr)
                            if not ok { rc = 9 }
                        }
                    }
                }
            }
            0
        }
    }
    if rc != 0 { return rc }

    // 3x3 MultiRaftNode isolation check
    var net2 = sim_net_new(105, 3, ncfg)
    let nid2 = net2.handle()
    var mdisks: [FaultSimDevice; 9] = [
        sim_disk_init(200, fault_config_none()), sim_disk_init(201, fault_config_none()), sim_disk_init(202, fault_config_none()),
        sim_disk_init(203, fault_config_none()), sim_disk_init(204, fault_config_none()), sim_disk_init(205, fault_config_none()),
        sim_disk_init(206, fault_config_none()), sim_disk_init(207, fault_config_none()), sim_disk_init(208, fault_config_none()),
    ]
    var mstores: [MvccStore; 9] = [
        mvcc_new(64, metrics_handle_none()), mvcc_new(64, metrics_handle_none()), mvcc_new(64, metrics_handle_none()),
        mvcc_new(64, metrics_handle_none()), mvcc_new(64, metrics_handle_none()), mvcc_new(64, metrics_handle_none()),
        mvcc_new(64, metrics_handle_none()), mvcc_new(64, metrics_handle_none()), mvcc_new(64, metrics_handle_none()),
    ]
    var mnodes: [MultiRaftNode; 3] = [
        multi_raft_new(0, 3, nid2),
        multi_raft_new(1, 3, nid2),
        multi_raft_new(2, 3, nid2),
    ]
    var ni: usize = 0
    while ni < 3 {
        var gi: usize = 0
        while gi < 3 {
            let s = ni * 3 + gi
            if multi_raft_add_group(inout mnodes[ni], u16(1 + gi), 256, mdisks[s].handle(), mstores[s].handle(), metrics_handle_none()) < 0 { return 10 }
            gi += 1
        }
        ni += 1
    }
    let _p2 = ply BlockDevice(sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages) {
        ply Network(sim_net_send, sim_net_now_ms, sim_net_random_u64) {
            var t: i32 = 0
            while t < 45 {
                sim_net_advance_ms(nid2, 20)
                var pkt = SimPacket { from_node: 0, to_node: 0, deliver_at_ms: 0, seq: 0, data: unsafe { 0 as *mut u8 }, len: 0 }
                while sim_net_pop_due(nid2, inout pkt) {
                    if pkt.to_node < 3 {
                        sim_net_set_node(nid2, pkt.to_node)
                        let _h = multi_raft_handle_msg(inout mnodes[usize(pkt.to_node)], pkt.data as *u8, pkt.len)
                    }
                    sim_packet_free(inout pkt)
                }
                var i: u32 = 0
                while i < 3 { sim_net_set_node(nid2, i); multi_raft_tick_all(inout mnodes[usize(i)]); i += 1 }
                t += 1
            }
            var g: usize = 0
            while g < 3 {
                var i: u32 = 0
                while i < 3 {
                    if multi_raft_is_leader(mnodes[usize(i)], u16(1 + g)) {
                        sim_net_set_node(nid2, i)
                        let _mp = multi_raft_propose(inout mnodes[usize(i)], u16(1 + g), RAFT_OP_PUT, 7, u64(500 + g))
                        break
                    }
                    i += 1
                }
                g += 1
            }
            t = 0
            while t < 25 {
                sim_net_advance_ms(nid2, 20)
                var pkt = SimPacket { from_node: 0, to_node: 0, deliver_at_ms: 0, seq: 0, data: unsafe { 0 as *mut u8 }, len: 0 }
                while sim_net_pop_due(nid2, inout pkt) {
                    if pkt.to_node < 3 {
                        sim_net_set_node(nid2, pkt.to_node)
                        let _h = multi_raft_handle_msg(inout mnodes[usize(pkt.to_node)], pkt.data as *u8, pkt.len)
                    }
                    sim_packet_free(inout pkt)
                }
                var i: u32 = 0
                while i < 3 { sim_net_set_node(nid2, i); multi_raft_tick_all(inout mnodes[usize(i)]); i += 1 }
                t += 1
            }
            ni = 0
            while ni < 3 and rc == 0 {
                var gi: usize = 0
                while gi < 3 and rc == 0 {
                    var tx = mvcc_tx_begin(mstores[ni * 3 + gi].handle(), TxMode.ReadOnly)
                    var gv: u64 = 0
                    if not mvcc_tx_get(inout tx, 7, inout gv) or gv != u64(500 + gi) { rc = 11 }
                    mvcc_tx_rollback(inout tx)
                    gi += 1
                }
                ni += 1
            }
            0
        }
    }
    multi_raft_free(inout mnodes[0])
    multi_raft_free(inout mnodes[1])
    multi_raft_free(inout mnodes[2])
    return rc
}
`
	runArm64QemuBinary(t, pillc, repoRoot, "m5_arm64_mvcc_raft", mvccRaftSrc)
}
