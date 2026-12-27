// experiments/exp_a_scaling/workloads/mat_loop.rs: scaled integer multiply-accumulate loop (base: 200 x 256 x 256)
use std::hint::black_box;
use std::time::Instant;

#[inline(never)]
fn mat_loop_kernel(er: i64, ei: i64, ej: i64, seed: i64) -> i64 {
    let mut acc: i64 = 0;
    for r in 0..er {
        for i in 0..ei {
            for j in 0..ej {
                let a = (i * 3 + r + seed) & 127;
                let b = (j * 5 + r + seed) & 127;
                acc = acc.wrapping_add(a.wrapping_mul(b).wrapping_add(a ^ b));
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
    let seed = arg_u64(&args, 5, 0) as i64;
    if den == 0 {
        std::process::exit(2);
    }

    let rec_n = iters.max(1) as usize;
    let mut rec_ns = vec![0i64; rec_n];
    let mut rec_chk = vec![0u64; rec_n];

    let s0 = Instant::now();
    let er = ((200u64 * num) / den) as i64;
    let ei = 256i64;
    let ej = 256i64;
    let setup_ns = s0.elapsed().as_nanos() as i64;

    let mut last_chk: u64 = 0;
    for _ in 0..warmup {
        let acc = mat_loop_kernel(black_box(er), black_box(ei), black_box(ej), black_box(seed));
        last_chk = black_box(acc) as u64;
    }

    for it in 0..(iters as usize) {
        let t0 = Instant::now();
        let acc = black_box(mat_loop_kernel(
            black_box(er),
            black_box(ei),
            black_box(ej),
            black_box(seed),
        ));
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
