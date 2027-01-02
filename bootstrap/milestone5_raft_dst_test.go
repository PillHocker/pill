package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMilestone5RaftNetworkAndClusterDstWinAndLinux(t *testing.T) {
	// 1. Deterministic FaultSimNetwork replay + asymmetric partition + loopback TcpNetwork framing
	netSrc := `import std.io.block { * }
import std.net.tcp { * }
import std.net.effect_net { * }
import std.sim.net { * }
import std.sync.atomic { * }
import std.sync.mutex { SharedAtomicI64 }
import std.thread { * }

fn run_replay(seed: u64) -> u64 {
    let cfg = NetFaultConfig {
        drop_ppm: 200000,
        dup_ppm: 150000,
        reorder_ppm: 400000,
        min_latency_ms: 2,
        max_latency_ms: 20,
    }
    var net = sim_net_new(seed, 3, cfg)
    let nid = net.handle()
    sim_net_set_skew(nid, 1, 50)
    sim_net_set_skew(nid, 2, -5)
    let _r = ply Network(sim_net_send, sim_net_now_ms, sim_net_random_u64) {
        sim_net_set_node(nid, 0)
        var msg: [u8; 8] = [1, 2, 3, 4, 5, 6, 7, 8]
        var i: u32 = 0
        while i < 20 {
            let _e = Network.send(nid, 1, (&msg[0]) as *u8, 8)
            sim_net_advance_ms(nid, 5)
            i += 1
        }
        0
    }
    // Separate zero-drop network verifies asymmetric partition & heal deterministically.
    var pnet = sim_net_new(seed + 1, 3, net_fault_none())
    let pid = pnet.handle()
    let prc: i32 = ply Network(sim_net_send, sim_net_now_ms, sim_net_random_u64) {
        var msg: [u8; 8] = [1, 2, 3, 4, 5, 6, 7, 8]
        sim_net_block_link(pid, 0, 2, true)
        sim_net_set_node(pid, 0)
        let _e1 = Network.send(pid, 2, (&msg[0]) as *u8, 8)
        sim_net_set_node(pid, 2)
        let _e2 = Network.send(pid, 0, (&msg[0]) as *u8, 8)
        sim_net_advance_ms(pid, 100)
        var pkt = SimPacket { from_node: 0, to_node: 0, deliver_at_ms: 0, seq: 0, data: unsafe { 0 as *mut u8 }, len: 0 }
        var got_2_to_0 = false
        var got_0_to_2 = false
        while sim_net_pop_due(pid, inout pkt) {
            if pkt.from_node == 2 and pkt.to_node == 0 { got_2_to_0 = true }
            if pkt.from_node == 0 and pkt.to_node == 2 { got_0_to_2 = true }
            sim_packet_free(inout pkt)
        }
        if not got_2_to_0 or got_0_to_2 { 1 }
        else {
            sim_net_heal_all(pid)
            sim_net_set_node(pid, 0)
            let _e3 = Network.send(pid, 2, (&msg[0]) as *u8, 8)
            sim_net_advance_ms(pid, 100)
            while sim_net_pop_due(pid, inout pkt) {
                if pkt.from_node == 0 and pkt.to_node == 2 { got_0_to_2 = true }
                sim_packet_free(inout pkt)
            }
            if not got_0_to_2 { 2 } else { 0 }
        }
    }
    if prc != 0 { return 0 }
    return sim_net_trace_hash(nid) ^ sim_net_trace_hash(pid)
}

fn main() -> i32 {
    let h1 = run_replay(987654321)
    let h2 = run_replay(987654321)
    let h3 = run_replay(123456789)
    if h1 == 0 or h1 != h2 or h1 == h3 { return 1 }

    // Loopback TcpNetwork framing roundtrip (127.0.0.1:0)
    var port: u16 = 0
    let lfd = tcp_listen_ipv4_ephemeral(net_ipv4(127, 0, 0, 1), 8, inout port)
    if lfd < 0 or port == 0 { return 2 }
    let srv_ok = SharedAtomicI64.new(0)
    scope(|s: sink Scope| {
        s.spawn(|| {
            let cfd = tcp_accept_timeout_ms(lfd, 5000)
            if cfd >= 0 {
                let _rt = tcp_set_read_timeout_ms(cfd, 5000)
                var buf: [u8; 64] = [0; 64]
                let n = tcp_net_recv_frame(cfd, (&buf[0]) as *mut u8, 64)
                if n == 5 and buf[0] == b'h' and buf[4] == b'o' {
                    srv_ok.store(1, ORDER_RELEASE())
                }
                let _cl = tcp_close_fd(cfd)
            }
        })
        var tnet = tcp_net_new(3000)
        let nh = tnet.handle()
        if not tcp_net_set_peer(nh, 1, net_ipv4(127, 0, 0, 1), port) {
            srv_ok.store(-1, ORDER_RELEASE())
        } else {
            let payload = "hello"
            let rc: i32 = ply Network(tcp_net_send, tcp_net_now_ms, tcp_net_random_u64) {
                if io_is_ok(Network.send(nh, 1, payload.ptr, u64(payload.len))) { 0 } else { 1 }
            }
            if rc != 0 { srv_ok.store(-2, ORDER_RELEASE()) }
        }
    })
    let _cll = tcp_close_fd(lfd)
    if srv_ok.load(ORDER_ACQUIRE()) != 1 { return 3 }
    return 0
}
`
	runPillWinAndLinux(t, "m5_sim_net_tcp_test", netSrc)

	// 2. 3-node and 5-node Raft Cluster DST (200 Win MIR, 100 Win --check-memory, 1,000 Linux ELF64)
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("abs repo root: %v", err)
	}
	pillc := filepath.Join(os.TempDir(), "pillc_m5c.exe")
	if _, err := os.Stat(pillc); err != nil {
		pillc = buildCompilerBinary(t)
	}

	makeRaftSrc := func(seeds3 string, seeds5 string) string {
		return `import std.db.raft.fuzz_cluster { * }

fn main() -> i32 {
    let r3 = raft_cluster_dst_run(1, ` + seeds3 + `, 3, 180, 100000)
    if r3.election_violations != 0 { return 1 }
    if r3.log_match_violations != 0 { return 2 }
    if r3.state_machine_violations != 0 { return 3 }
    if r3.linearizability_violations != 0 { return 4 }
    if r3.seeds_run != ` + seeds3 + ` { return 5 }
    if r3.total_committed_ops < ` + seeds3 + ` { return 6 }

    let r5 = raft_cluster_dst_run(50000, ` + seeds5 + `, 5, 160, 100000)
    if r5.election_violations != 0 { return 11 }
    if r5.log_match_violations != 0 { return 12 }
    if r5.state_machine_violations != 0 { return 13 }
    if r5.linearizability_violations != 0 { return 14 }
    if r5.seeds_run != ` + seeds5 + ` { return 15 }
    if r5.total_committed_ops < ` + seeds5 + ` { return 16 }
    return 0
}
`
	}

	tmpDir := t.TempDir()
	// Windows MIR (200 3-node + 20 5-node)
	wSrc := filepath.Join(tmpDir, "m5_raft_w.pill")
	os.WriteFile(wSrc, []byte(makeRaftSrc("200", "20")), 0644)
	wExe := filepath.Join(tmpDir, "m5_raft_w.exe")
	cmd := exec.Command(pillc, "build", wSrc, "-o", wExe)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("raft win build failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(wExe).CombinedOutput(); err != nil {
		t.Fatalf("raft win run failed: %v\n%s", err, out)
	}

	// Windows --check-memory (100 3-node + 10 5-node)
	cSrc := filepath.Join(tmpDir, "m5_raft_c.pill")
	os.WriteFile(cSrc, []byte(makeRaftSrc("100", "10")), 0644)
	cExe := filepath.Join(tmpDir, "m5_raft_c.exe")
	cmd = exec.Command(pillc, "build", "--check-memory", cSrc, "-o", cExe)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("raft check-mem build failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(cExe).CombinedOutput(); err != nil {
		t.Fatalf("raft check-mem run failed: %v\n%s", err, out)
	}

	// Linux ELF64 (1,000 3-node + 50 5-node)
	if !wslAvailable() {
		t.Skip("WSL unavailable for 1000-seed Linux Raft DST")
	}
	lSrc := filepath.Join(tmpDir, "m5_raft_l.pill")
	os.WriteFile(lSrc, []byte(makeRaftSrc("1000", "50")), 0644)
	lBin := filepath.Join(tmpDir, "m5_raft_l")
	cmd = exec.Command(pillc, "build", "--target", "linux", lSrc, "-o", lBin)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("raft linux build failed: %v\n%s", err, out)
	}
	if rc, out := runLinuxElfResolved(t, lBin); rc != 0 {
		t.Fatalf("raft linux 1000-seed run failed rc=%d:\n%s", rc, out)
	}

	// 3. Explicit feature tests: Pre-Vote disruption prevention, Log Compaction + InstallSnapshot,
	//    and Dynamic Membership (AddNode 3->4, RemoveNode 4->3).
	featSrc := `import std.io.block { * }
import std.net.effect_net { * }
import std.sim.disk { * }
import std.sim.net { * }
import std.db.metrics { metrics_handle_none }
import std.db.mvcc.tx { * }
import std.db.raft.wire { * }
import std.db.raft.node { * }

fn pump(net_id: u64, nodes: inout [RaftNode; 4], count: usize, ticks: u32) / BlockDevice + Network {
    var t: u32 = 0
    while t < ticks {
        sim_net_advance_ms(net_id, 20)
        var pkt = SimPacket { from_node: 0, to_node: 0, deliver_at_ms: 0, seq: 0, data: unsafe { 0 as *mut u8 }, len: 0 }
        while sim_net_pop_due(net_id, inout pkt) {
            if usize(pkt.to_node) < count and nodes[usize(pkt.to_node)].alive {
                sim_net_set_node(net_id, pkt.to_node)
                raft_handle_msg(inout nodes[usize(pkt.to_node)], pkt.data as *u8, pkt.len)
            }
            sim_packet_free(inout pkt)
        }
        var ni: usize = 0
        while ni < count {
            if nodes[ni].alive {
                sim_net_set_node(net_id, u32(ni))
                raft_tick(inout nodes[ni])
            }
            ni += 1
        }
        t += 1
    }
}

fn find_leader(nodes: let [RaftNode; 4], count: usize) -> i32 {
    var i: usize = 0
    while i < count {
        if nodes[i].alive and nodes[i].role == RAFT_LEADER { return i32(i) }
        i += 1
    }
    return -1
}

fn main() -> i32 {
    var net = sim_net_new(777, 4, net_fault_none())
    let nid = net.handle()
    // Start with 3-node cluster (0, 1, 2); node 3 starts isolated and joins later.
    sim_net_partition_node(nid, 3)

    var disks: [FaultSimDevice; 4] = [
        sim_disk_init(11, fault_config_none()),
        sim_disk_init(22, fault_config_none()),
        sim_disk_init(33, fault_config_none()),
        sim_disk_init(44, fault_config_none()),
    ]
    var stores: [MvccStore; 4] = [
        mvcc_new(64, metrics_handle_none()),
        mvcc_new(64, metrics_handle_none()),
        mvcc_new(64, metrics_handle_none()),
        mvcc_new(64, metrics_handle_none()),
    ]
    var nodes: [RaftNode; 4] = [
        raft_node_new(0, 3, 256, disks[0].handle(), nid, stores[0].handle(), metrics_handle_none()),
        raft_node_new(1, 3, 256, disks[1].handle(), nid, stores[1].handle(), metrics_handle_none()),
        raft_node_new(2, 3, 256, disks[2].handle(), nid, stores[2].handle(), metrics_handle_none()),
        raft_node_new(3, 3, 256, disks[3].handle(), nid, stores[3].handle(), metrics_handle_none()),
    ]
    nodes[0].compact_threshold = 12
    nodes[1].compact_threshold = 12
    nodes[2].compact_threshold = 12
    nodes[3].compact_threshold = 12

    var rc: i32 = 0
    let _ply_done = ply BlockDevice(sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages) {
        ply Network(sim_net_send, sim_net_now_ms, sim_net_random_u64) {
            pump(nid, inout nodes, 3, 40)
            let ldr_i = find_leader(nodes, 3)
            if ldr_i < 0 { rc = 1 }
            else {
                let ldr = usize(ldr_i)
                let stable_term = nodes[ldr].current_term

                // (a) Pre-Vote disruption test: partition follower iso, run ticks, verify term does NOT inflate!
                let iso: usize = (ldr + 1) % 3
                sim_net_partition_node(nid, u32(iso))
                pump(nid, inout nodes, 3, 40)
                if nodes[iso].current_term != stable_term { rc = 2 }
                else {
                    // (b) Write 30 keys while iso is partitioned -> triggers compaction & snapshot on majority!
                    var k: u64 = 1
                    while k <= 30 {
                        sim_net_set_node(nid, u32(ldr))
                        let _p = raft_propose(inout nodes[ldr], RAFT_OP_PUT, k, k * 100)
                        pump(nid, inout nodes, 3, 4)
                        k += 1
                    }
                    if nodes[ldr].snapshot_index == 0 { rc = 3 }
                    else {
                        // Heal iso (still keep node 3 partitioned): leader sends InstallSnapshot, iso catches up!
                        sim_net_heal_all(nid)
                        sim_net_partition_node(nid, 3)
                        pump(nid, inout nodes, 3, 30)
                        if nodes[ldr].current_term != stable_term { rc = 4 }
                        else {
                            var tx_iso = mvcc_tx_begin(stores[iso].handle(), TxMode.ReadOnly)
                            var gv: u64 = 0
                            let ok1 = mvcc_tx_get(inout tx_iso, 1, inout gv) and gv == 100
                            let ok30 = mvcc_tx_get(inout tx_iso, 30, inout gv) and gv == 3000
                            mvcc_tx_rollback(inout tx_iso)
                            if not ok1 or not ok30 { rc = 5 }
                            else {
                                // (c) Dynamic membership: unpartition node 3, AddNode(3) 3->4, replicate key 99, RemoveNode 4->3!
                                sim_net_heal_all(nid)
                                sim_net_set_node(nid, u32(ldr))
                                if raft_propose_add_node(inout nodes[ldr], 3) <= 0 { rc = 6 }
                                else {
                                    pump(nid, inout nodes, 4, 40)
                                    let ldr2_i = find_leader(nodes, 4)
                                    if ldr2_i < 0 { rc = 7 }
                                    else {
                                        let ldr2 = usize(ldr2_i)
                                        if (nodes[ldr2].config_mask & 15) != 15 { rc = 8 }
                                        else {
                                            sim_net_set_node(nid, u32(ldr2))
                                            let _pk = raft_propose(inout nodes[ldr2], RAFT_OP_PUT, 99, 9999)
                                            pump(nid, inout nodes, 4, 25)
                                            var tx3 = mvcc_tx_begin(stores[3].handle(), TxMode.ReadOnly)
                                            let ok99 = mvcc_tx_get(inout tx3, 99, inout gv) and gv == 9999
                                            mvcc_tx_rollback(inout tx3)
                                            if not ok99 { rc = 9 }
                                            else {
                                                // Remove a non-leader member
                                                let rm_id: u32 = u32((ldr2 + 1) % 4)
                                                sim_net_set_node(nid, u32(ldr2))
                                                if raft_propose_remove_node(inout nodes[ldr2], rm_id) <= 0 { rc = 10 }
                                                else {
                                                    pump(nid, inout nodes, 4, 30)
                                                    if (nodes[ldr2].config_mask & (u64(1) << u64(rm_id))) != 0 { rc = 11 }
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
            0
        }
    }
    return rc
}
`
	runPillWinAndLinux(t, "m5_raft_features_test", featSrc)

	// 3. Unbounded streaming chunked InstallSnapshot (600 keys -> 5 chunks of 128 KVs) + 3-node x 3-group MultiRaftNode
	multiSrc := `import std.io.block { BlockDevice }
import std.net.effect_net { Network }
import std.sim.disk { FaultSimDevice, fault_config_none, sim_disk_init, sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages }
import std.sim.net { NetFaultConfig, FaultSimNetwork, SimPacket, sim_net_new, sim_net_set_node, sim_net_advance_ms, sim_net_partition_node, sim_net_heal_all, sim_net_pop_due, sim_packet_free, sim_net_send, sim_net_now_ms, sim_net_random_u64 }
import std.db.metrics { metrics_handle_none }
import std.db.mvcc.tx { MvccStore, TxMode, mvcc_new, mvcc_live_count, mvcc_tx_begin, mvcc_tx_put, mvcc_tx_get, mvcc_tx_commit, mvcc_tx_rollback }
import std.db.raft.wire { RAFT_OP_PUT }
import std.db.raft.node { RaftNode, RAFT_LEADER, raft_node_new, raft_tick, raft_propose, raft_handle_msg, raft_maybe_compact }
import std.db.raft.multi_group { MultiRaftNode, multi_raft_new, multi_raft_free, multi_raft_add_group, multi_raft_handle_msg, multi_raft_tick_all, multi_raft_propose, multi_raft_is_leader }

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
        while i < 3 {
            sim_net_set_node(nid, i)
            raft_tick(inout nodes[usize(i)])
            i += 1
        }
        t += 1
    }
}

fn test_streaming_600_kv() -> i32 {
    let ncfg = NetFaultConfig { drop_ppm: 0, dup_ppm: 0, reorder_ppm: 0, min_latency_ms: 1, max_latency_ms: 2 }
    var net = sim_net_new(77, 3, ncfg)
    let nid = net.handle()
    var disks: [FaultSimDevice; 3] = [
        sim_disk_init(101, fault_config_none()),
        sim_disk_init(102, fault_config_none()),
        sim_disk_init(103, fault_config_none()),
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
            if ldr < 0 { rc = 1 }
            else {
                let l = usize(ldr)
                let iso = (l + 1) % 3
                // Partition iso, commit 600 distinct keys on majority, then compact leader!
                sim_net_partition_node(nid, u32(iso))
                var k: u64 = 1
                while k <= 600 {
                    sim_net_set_node(nid, u32(l))
                    let _pi = raft_propose(inout nodes[l], RAFT_OP_PUT, k, k * 7 + 3)
                    if (k % 12) == 0 { pump3(nid, inout nodes, 4) }
                    k += 1
                }
                pump3(nid, inout nodes, 30)
                nodes[l].compact_threshold = 1
                if not raft_maybe_compact(inout nodes[l]) { rc = 2 }
                else if nodes[l].log_start_page < 6 { rc = 3 }
                else {
                    // Heal iso: leader streams 600 KVs across 5 chunks (128+128+128+128+88)!
                    sim_net_heal_all(nid)
                    pump3(nid, inout nodes, 40)
                    let cnt = mvcc_live_count(stores[iso].handle())
                    if cnt != 600 { rc = 4 }
                    else {
                        var tx = mvcc_tx_begin(stores[iso].handle(), TxMode.ReadOnly)
                        var gv: u64 = 0
                        let ok1 = mvcc_tx_get(inout tx, 1, inout gv) and gv == 10
                        let ok300 = mvcc_tx_get(inout tx, 300, inout gv) and gv == 2103
                        let ok600 = mvcc_tx_get(inout tx, 600, inout gv) and gv == 4203
                        mvcc_tx_rollback(inout tx)
                        if not ok1 or not ok300 or not ok600 { rc = 5 }
                    }
                }
            }
            0
        }
    }
    return rc
}

fn test_multi_group_3x3() -> i32 {
    let ncfg = NetFaultConfig { drop_ppm: 0, dup_ppm: 0, reorder_ppm: 0, min_latency_ms: 1, max_latency_ms: 2 }
    var net = sim_net_new(88, 3, ncfg)
    let nid = net.handle()
    var disks: [FaultSimDevice; 9] = [
        sim_disk_init(200, fault_config_none()), sim_disk_init(201, fault_config_none()), sim_disk_init(202, fault_config_none()),
        sim_disk_init(203, fault_config_none()), sim_disk_init(204, fault_config_none()), sim_disk_init(205, fault_config_none()),
        sim_disk_init(206, fault_config_none()), sim_disk_init(207, fault_config_none()), sim_disk_init(208, fault_config_none()),
    ]
    var stores: [MvccStore; 9] = [
        mvcc_new(64, metrics_handle_none()), mvcc_new(64, metrics_handle_none()), mvcc_new(64, metrics_handle_none()),
        mvcc_new(64, metrics_handle_none()), mvcc_new(64, metrics_handle_none()), mvcc_new(64, metrics_handle_none()),
        mvcc_new(64, metrics_handle_none()), mvcc_new(64, metrics_handle_none()), mvcc_new(64, metrics_handle_none()),
    ]
    var mnodes: [MultiRaftNode; 3] = [
        multi_raft_new(0, 3, nid),
        multi_raft_new(1, 3, nid),
        multi_raft_new(2, 3, nid),
    ]
    var ni: usize = 0
    while ni < 3 {
        var gi: usize = 0
        while gi < 3 {
            let slot = ni * 3 + gi
            if multi_raft_add_group(inout mnodes[ni], u16(10 + gi), 256, disks[slot].handle(), stores[slot].handle(), metrics_handle_none()) < 0 {
                return 10
            }
            gi += 1
        }
        ni += 1
    }
    var rc: i32 = 0
    let _p = ply BlockDevice(sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages) {
        ply Network(sim_net_send, sim_net_now_ms, sim_net_random_u64) {
            var t: i32 = 0
            while t < 45 {
                sim_net_advance_ms(nid, 20)
                var pkt = SimPacket { from_node: 0, to_node: 0, deliver_at_ms: 0, seq: 0, data: unsafe { 0 as *mut u8 }, len: 0 }
                while sim_net_pop_due(nid, inout pkt) {
                    if pkt.to_node < 3 {
                        sim_net_set_node(nid, pkt.to_node)
                        let _h = multi_raft_handle_msg(inout mnodes[usize(pkt.to_node)], pkt.data as *u8, pkt.len)
                    }
                    sim_packet_free(inout pkt)
                }
                var i: u32 = 0
                while i < 3 { sim_net_set_node(nid, i); multi_raft_tick_all(inout mnodes[usize(i)]); i += 1 }
                t += 1
            }
            // Propose distinct values into each of the 3 groups (10, 11, 12)
            var g: usize = 0
            while g < 3 {
                let gid = u16(10 + g)
                var found = false
                var i: u32 = 0
                while i < 3 {
                    if multi_raft_is_leader(mnodes[usize(i)], gid) {
                        sim_net_set_node(nid, i)
                        if multi_raft_propose(inout mnodes[usize(i)], gid, RAFT_OP_PUT, 42, u64(1000 + g)) <= 0 { rc = 11 }
                        found = true
                        break
                    }
                    i += 1
                }
                if not found { rc = 12 }
                g += 1
            }
            t = 0
            while t < 25 {
                sim_net_advance_ms(nid, 20)
                var pkt = SimPacket { from_node: 0, to_node: 0, deliver_at_ms: 0, seq: 0, data: unsafe { 0 as *mut u8 }, len: 0 }
                while sim_net_pop_due(nid, inout pkt) {
                    if pkt.to_node < 3 {
                        sim_net_set_node(nid, pkt.to_node)
                        let _h = multi_raft_handle_msg(inout mnodes[usize(pkt.to_node)], pkt.data as *u8, pkt.len)
                    }
                    sim_packet_free(inout pkt)
                }
                var i: u32 = 0
                while i < 3 { sim_net_set_node(nid, i); multi_raft_tick_all(inout mnodes[usize(i)]); i += 1 }
                t += 1
            }
            // Verify strict group isolation across all 9 stores
            ni = 0
            while ni < 3 and rc == 0 {
                var gi: usize = 0
                while gi < 3 and rc == 0 {
                    var tx = mvcc_tx_begin(stores[ni * 3 + gi].handle(), TxMode.ReadOnly)
                    var gv: u64 = 0
                    if not mvcc_tx_get(inout tx, 42, inout gv) or gv != u64(1000 + gi) {
                        rc = 13 + i32(gi)
                    }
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

fn main() -> i32 {
    let r1 = test_streaming_600_kv()
    if r1 != 0 { return r1 }
    let r2 = test_multi_group_3x3()
    if r2 != 0 { return r2 }
    return 0
}
`
	runPillWinAndLinux(t, "m5_raft_streaming_multi_test", multiSrc)

	// 4. Hostile crash-injection during expanding CoW ping-pong snapshot resize + live non-empty suffix migration
	cowSrc := `import std.io.block { IoError, BlockDevice, PageBuf, io_is_ok }
import std.net.effect_net { Network }
import std.sim.disk { FaultConfig, FaultSimDevice, fault_config_none, sim_disk_init, sim_disk_set_faults, sim_disk_crash, sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages }
import std.sim.net { NetFaultConfig, FaultSimNetwork, sim_net_new, sim_net_send, sim_net_now_ms, sim_net_random_u64 }
import std.db.metrics { metrics_handle_none }
import std.db.mvcc.tx { MvccStore, TxMode, mvcc_new, mvcc_live_count, mvcc_tx_begin, mvcc_tx_get, mvcc_tx_rollback }
import std.db.raft.wire { RAFT_OP_PUT }
import std.db.raft.node { RaftNode, RAFT_LEADER, raft_node_new, raft_recover, raft_propose, raft_maybe_compact, raft_log_entry_at }

struct CrashWrap {
    disk_h: u64,
    disk_ptr: *mut FaultSimDevice,
    inject_on: bool,
    op_idx: i32,
    crash_at: i32,
    crashed: bool,
}

fn cw_read(wh: u64, pid: u64, dst: inout PageBuf) -> IoError {
    let w = unsafe { wh as *mut CrashWrap }
    return sim_read_page(unsafe { w[0].disk_h }, pid, inout dst)
}

fn cw_write(wh: u64, pid: u64, src: let PageBuf) -> IoError {
    var w = unsafe { wh as *mut CrashWrap }
    let err = sim_write_page(unsafe { w[0].disk_h }, pid, src)
    unsafe {
        if w[0].inject_on and not w[0].crashed {
            w[0].op_idx += 1
            if w[0].op_idx == w[0].crash_at {
                w[0].crashed = true
                var dp = w[0].disk_ptr
                sim_disk_crash(inout dp[0])
                return IoError.Unknown
            }
        }
    }
    return err
}

fn cw_sync(wh: u64) -> IoError {
    var w = unsafe { wh as *mut CrashWrap }
    unsafe {
        if w[0].inject_on and not w[0].crashed {
            w[0].op_idx += 1
            if w[0].op_idx == w[0].crash_at {
                w[0].crashed = true
                var dp = w[0].disk_ptr
                sim_disk_crash(inout dp[0])
                return IoError.Unknown
            }
        }
    }
    return sim_sync(unsafe { w[0].disk_h })
}

fn cw_num(wh: u64) -> u64 {
    let w = unsafe { wh as *mut CrashWrap }
    return sim_num_pages(unsafe { w[0].disk_h })
}

fn cw_trunc(wh: u64, cnt: u64) -> IoError {
    let w = unsafe { wh as *mut CrashWrap }
    return sim_truncate_pages(unsafe { w[0].disk_h }, cnt)
}

fn check_kv_range(store: let MvccStore, lo: u64, hi: u64) -> bool {
    var tx = mvcc_tx_begin(store.handle(), TxMode.ReadOnly)
    var k = lo
    while k <= hi {
        var gv: u64 = 0
        if not mvcc_tx_get(inout tx, k, inout gv) or gv != k * 11 + 5 {
            mvcc_tx_rollback(inout tx)
            return false
        }
        k += 1
    }
    mvcc_tx_rollback(inout tx)
    return true
}

fn check_log_range(n: let RaftNode, lo: u64, hi: u64) -> bool {
    var idx = lo
    while idx <= hi {
        let e = raft_log_entry_at(n, idx)
        if e.op != RAFT_OP_PUT or e.key != idx or e.val != idx * 11 + 5 {
            return false
        }
        idx += 1
    }
    return true
}

fn test_cow_expanding_snapshot_crash_atomicity() -> i32 {
    let ncfg = NetFaultConfig { drop_ppm: 0, dup_ppm: 0, reorder_ppm: 0, min_latency_ms: 1, max_latency_ms: 2 }
    var net = sim_net_new(99, 3, ncfg)
    let nid = net.handle()
    var saw_pre = false
    var saw_post = false
    var saw_reclaim = false

    var cut: i32 = 1
    while cut <= 20 {
        var disk = sim_disk_init(u64(500 + cut), fault_config_none())
        var wrap = CrashWrap {
            disk_h: disk.handle(),
            disk_ptr: (&disk) as *mut FaultSimDevice,
            inject_on: false,
            op_idx: 0,
            crash_at: cut,
            crashed: false,
        }
        let wh = u64((&wrap) as usize)
        var store = mvcc_new(2048, metrics_handle_none())
        var node = raft_node_new(0, 1, 2048, wh, nid, store.handle(), metrics_handle_none())
        node.role = RAFT_LEADER
        node.current_term = 1

        var rc: i32 = 0
        let _p = ply BlockDevice(cw_read, cw_write, cw_sync, cw_num, cw_trunc) {
            ply Network(sim_net_send, sim_net_now_ms, sim_net_random_u64) {
                // Phase A: commit 100 keys and compact -> snapshot A at page 2 (2 pages)
                var k: u64 = 1
                while k <= 100 {
                    if raft_propose(inout node, RAFT_OP_PUT, k, k * 11 + 5) <= 0 { rc = 1; break }
                    k += 1
                }
                if rc == 0 {
                    node.compact_threshold = 1
                    if not raft_maybe_compact(inout node) { rc = 2 }
                    else if node.snap_start_page != 2 or node.snap_page_count != 2 { rc = 3 }
                }
                // Phase B: commit 101..600 (expanding snapshot B = 4 pages) + append uncommitted suffix 601..750 (2 log pages)
                if rc == 0 {
                    node.compact_threshold = 0
                    k = 101
                    while k <= 600 {
                        if raft_propose(inout node, RAFT_OP_PUT, k, k * 11 + 5) <= 0 { rc = 4; break }
                        k += 1
                    }
                }
                if rc == 0 {
                    node.num_nodes = 3
                    node.config_mask = 7
                    k = 601
                    while k <= 750 {
                        if raft_propose(inout node, RAFT_OP_PUT, k, k * 11 + 5) <= 0 { rc = 5; break }
                        k += 1
                    }
                    if node.last_applied != 600 or node.log_len != 750 { rc = 6 }
                }
                if rc == 0 {
                    let old_live_hi = node.log_start_page + 6 // entries 101..750 = 650 entries = 6 pages
                    // Inject 50% torn 512B sectors on dirty pages + forced crash at write/sync #cut
                    let torn = FaultConfig { read_error_ppm: 0, write_error_ppm: 0, bitflip_ppm: 0, torn_write_ppm: 500000, sync_error_ppm: 0 }
                    sim_disk_set_faults(inout disk, torn)
                    node.compact_threshold = 1
                    wrap.inject_on = true
                    wrap.op_idx = 0
                    wrap.crashed = false
                    let ok_comp = raft_maybe_compact(inout node)
                    wrap.inject_on = false
                    sim_disk_set_faults(inout disk, fault_config_none())

                    if not wrap.crashed {
                        if not ok_comp { rc = 7 }
                        else if node.snap_start_page < old_live_hi or node.snap_page_count != 4 or node.log_start_page != node.snap_start_page + 4 { rc = 8 }
                        else {
                            // Verify ping-pong reclamation back to low page 2 after suffix advances and high slot fits above 2+4=6
                            let saved_hi_ssp = node.snap_start_page
                            node.commit_index = 750
                            node.last_applied = 750
                            node.num_nodes = 1
                            node.config_mask = 1
                            if saved_hi_ssp >= 6 and raft_maybe_compact(inout node) {
                                if node.snap_start_page == 2 and node.log_start_page == 6 {
                                    saw_reclaim = true
                                } else {
                                    rc = 9
                                }
                            } else {
                                rc = 10
                            }
                        }
                    } else {
                        // Recover into a brand-new RaftNode + MvccStore and require exact pre- or post-state!
                        var rstore = mvcc_new(2048, metrics_handle_none())
                        var rnode = raft_node_new(0, 1, 2048, wh, nid, rstore.handle(), metrics_handle_none())
                        if not raft_recover(inout rnode) { rc = 11 }
                        else if rnode.log_len != 750 { rc = 12 }
                        else if rnode.snapshot_index == 100 {
                            if rnode.snap_start_page != 2 or rnode.snap_page_count != 2 { rc = 13 }
                            else if mvcc_live_count(rstore.handle()) != 100 { rc = 14 }
                            else if not check_kv_range(rstore, 1, 100) { rc = 15 }
                            else if not check_log_range(rnode, 101, 750) { rc = 16 }
                            else { saw_pre = true }
                        } else if rnode.snapshot_index == 600 {
                            if rnode.snap_start_page < old_live_hi or rnode.snap_page_count != 4 { rc = 17 }
                            else if mvcc_live_count(rstore.handle()) != 600 { rc = 18 }
                            else if not check_kv_range(rstore, 1, 600) { rc = 19 }
                            else if not check_log_range(rnode, 601, 750) { rc = 20 }
                            else { saw_post = true }
                        } else {
                            rc = 21
                        }
                    }
                }
                0
            }
        }
        if rc != 0 { return rc }
        if not wrap.crashed { break }
        cut += 1
    }
    if not saw_pre { return 30 }
    if not saw_post { return 31 }
    if not saw_reclaim { return 32 }
    return 0
}

fn main() -> i32 {
    return test_cow_expanding_snapshot_crash_atomicity()
}
`
	runPillWinAndLinux(t, "m5_raft_cow_crash_test", cowSrc)
}
