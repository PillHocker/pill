// experiments/exp_a_scaling/workloads/count_bytes.rs: scaled newline counting (base: 4 MiB x 32 passes)
use std::hint::black_box;
use std::time::Instant;

#[inline(never)]
fn count_nl(b: &[u8]) -> i64 {
    let mut c: i64 = 0;
    for &x in b {
        if x == b'\n' {
            c += 1;
        }
    }
    c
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
    let n = ((4_194_304u64 * num) / den) as usize;
    let mut buf = Vec::<u8>::new();
    if buf.try_reserve_exact(n).is_err() {
        std::process::exit(42);
    }
    for i in 0..n {
        buf.push(if ((i as u64).wrapping_add(seed)) % 64 == 63 { b'\n' } else { b'a' });
    }
    let setup_ns = s0.elapsed().as_nanos() as i64;

    let mut last_chk: u64 = 0;
    for _ in 0..warmup {
        let mut total: i64 = 0;
        for _ in 0..32 {
            total += count_nl(black_box(&buf));
        }
        last_chk = black_box(total) as u64;
    }

    for it in 0..(iters as usize) {
        let t0 = Instant::now();
        let mut total: i64 = 0;
        for _ in 0..32 {
            total += count_nl(black_box(&buf));
        }
        total = black_box(total);
        let dt = t0.elapsed().as_nanos() as i64;
        rec_ns[it] = dt;
        rec_chk[it] = total as u64;
        last_chk = total as u64;
    }

    println!("SETUP_NS {}", setup_ns);
    for it in 0..(iters as usize) {
        println!("ITER {} {} {}", it, rec_ns[it], rec_chk[it]);
    }
    println!("DONE {}", last_chk);
}
