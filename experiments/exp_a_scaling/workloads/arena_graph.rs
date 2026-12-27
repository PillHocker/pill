// experiments/exp_a_scaling/workloads/arena_graph.rs: scaled pointer-chasing graph walk (base: 16,384 nodes, 10.24M hops)
use std::hint::black_box;
use std::time::Instant;

#[derive(Clone, Copy)]
struct Node {
    val: i64,
    next: usize,
    alt: usize,
    _gen: i64,
}

#[inline(never)]
fn walk_graph(nodes: &[Node], starts: usize) -> i64 {
    let n = nodes.len();
    let mut acc: i64 = 0;
    for round in 0..20usize {
        for s in 0..starts {
            let mut cur = (s * 37 + round) % n;
            for _ in 0..256 {
                let node = nodes[cur];
                acc = acc.wrapping_add(node.val);
                cur = if (node.val & 1) == 0 { node.next } else { node.alt };
            }
        }
    }
    acc
}

fn arg_u64(args: &[String], idx: usize, defv: u64) -> u64 {
    args.get(idx).and_then(|s| s.parse::<u64>().ok()).unwrap_or(defv)
}

fn main() {
    let args: Vec<String> = std::env::args().collect();
    let num = arg_u64(&args, 1, 1);
    let den = arg_u64(&args, 2, 1);
    let warmup = arg_u64(&args, 3, 0);
    let iters = arg_u64(&args, 4, 1);
    let seed = arg_u64(&args, 5, 0);
    if den == 0 {
        std::process::exit(2);
    }

    let rec_n = iters.max(1) as usize;
    let mut rec_ns = vec![0i64; rec_n];
    let mut rec_chk = vec![0u64; rec_n];

    let s0 = Instant::now();
    let n_u64 = (16_384u64 * num) / den;
    let n = n_u64 as usize;
    let starts = ((2_000u64 * num) / den) as usize;
    let mut nodes = Vec::<Node>::new();
    if nodes.try_reserve_exact(n).is_err() {
        std::process::exit(42);
    }
    for i in 0..n {
        let iu = i as u64;
        nodes.push(Node {
            val: (i & 255) as i64,
            next: (iu.wrapping_mul(1103515245).wrapping_add(12345).wrapping_add(seed) % n_u64) as usize,
            alt: (iu.wrapping_mul(214013).wrapping_add(2531011).wrapping_add(seed) % n_u64) as usize,
            _gen: i as i64,
        });
    }
    let setup_ns = s0.elapsed().as_nanos() as i64;

    let mut last_chk: u64 = 0;
    for _ in 0..warmup {
        let acc = walk_graph(black_box(&nodes), black_box(starts));
        last_chk = black_box(acc) as u64;
    }

    for it in 0..(iters as usize) {
        let t0 = Instant::now();
        let acc = black_box(walk_graph(black_box(&nodes), black_box(starts)));
        let dt = t0.elapsed().as_nanos() as i64;
        rec_ns[it] = dt;
        rec_chk[it] = acc as u64;
        last_chk = acc as u64;
    }

    println!("SETUP_NS {}", setup_ns);
    for it in 0..(iters as usize) {
        println!("ITER {} {} {}", it, rec_ns[it], rec_chk[it]);
    }
    println!("DONE {}", last_chk);
}
