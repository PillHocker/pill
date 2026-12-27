// experiments/exp_a_scaling/workloads/simd_dot.rs: scaled i32 dot product (base: 2,000 x 16,384; plain loop for compiler auto-vec)
use std::hint::black_box;
use std::time::Instant;

#[inline(never)]
fn dot(x: &[i32], y: &[i32]) -> i64 {
    let mut s: i32 = 0;
    for (&a, &b) in x.iter().zip(y.iter()) {
        s = s.wrapping_add(a.wrapping_mul(b));
    }
    s as i64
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
    let n = ((16_384u64 * num) / den) as usize;
    let mut x = Vec::<i32>::new();
    let mut y = Vec::<i32>::new();
    if x.try_reserve_exact(n).is_err() || y.try_reserve_exact(n).is_err() {
        std::process::exit(42);
    }
    for i in 0..n {
        let iu = i as u64;
        x.push((iu.wrapping_mul(3).wrapping_add(1).wrapping_add(seed) & 31) as i32);
        y.push((iu.wrapping_mul(5).wrapping_add(2).wrapping_add(seed) & 31) as i32);
    }
    let setup_ns = s0.elapsed().as_nanos() as i64;

    let mut last_chk: u64 = 0;
    for _ in 0..warmup {
        let mut acc: i64 = 0;
        for _ in 0..2000 {
            acc += dot(black_box(&x), black_box(&y));
        }
        last_chk = black_box(acc) as u64;
    }

    for it in 0..(iters as usize) {
        let t0 = Instant::now();
        let mut acc: i64 = 0;
        for _ in 0..2000 {
            acc += dot(black_box(&x), black_box(&y));
        }
        acc = black_box(acc);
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
