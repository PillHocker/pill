// experiments/exp_a_scaling/workloads/matmul.rs: scaled dense f64 matrix multiply (base: 128x128, scaled by element count)
use std::hint::black_box;
use std::time::Instant;

fn isqrt_u64(x: u64) -> u64 {
    let mut r: u64 = 0;
    while (r + 1) * (r + 1) <= x {
        r += 1;
    }
    r
}

#[inline(never)]
fn matmul(a: &[f64], b: &[f64], c: &mut [f64], n: usize) {
    for i in 0..n {
        for j in 0..n {
            c[i * n + j] = 0.0;
        }
        for k in 0..n {
            let aik = a[i * n + k];
            let bo = k * n;
            let co = i * n;
            for j in 0..n {
                c[co + j] = c[co + j] + aik * b[bo + j];
            }
        }
    }
}

fn sum_chk(c: &[f64]) -> u64 {
    let mut sum = 0.0f64;
    for &v in c {
        sum = sum + v;
    }
    ((sum * 64.0) as i64) as u64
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
    let target_elems = (16_384u64 * num) / den;
    let r_sqrt = isqrt_u64(target_elems);
    let n = (((r_sqrt + 2) / 4) * 4).max(4) as usize;
    let total = n * n;
    let mut a = Vec::<f64>::new();
    let mut b = Vec::<f64>::new();
    let mut c = Vec::<f64>::new();
    if a.try_reserve_exact(total).is_err()
        || b.try_reserve_exact(total).is_err()
        || c.try_reserve_exact(total).is_err()
    {
        std::process::exit(42);
    }
    for i in 0..total {
        let iu = i as u64;
        a.push(((iu.wrapping_mul(7).wrapping_add(3).wrapping_add(seed)) & 31) as f64 * 0.125);
        b.push(((iu.wrapping_mul(11).wrapping_add(5).wrapping_add(seed)) & 31) as f64 * 0.125);
    }
    c.resize(total, 0.0);
    let setup_ns = s0.elapsed().as_nanos() as i64;

    let mut last_chk: u64 = 0;
    for _ in 0..warmup {
        for _ in 0..4 {
            matmul(black_box(&a), black_box(&b), black_box(&mut c), n);
        }
        last_chk = sum_chk(black_box(&c));
    }

    for it in 0..(iters as usize) {
        let t0 = Instant::now();
        for _ in 0..4 {
            matmul(black_box(&a), black_box(&b), black_box(&mut c), n);
        }
        let dt = t0.elapsed().as_nanos() as i64;
        let chk = sum_chk(black_box(&c));
        rec_ns[it] = dt;
        rec_chk[it] = chk;
        last_chk = chk;
    }

    println!("SETUP_NS {}", setup_ns);
    for it in 0..(iters as usize) {
        println!("ITER {} {} {}", it, rec_ns[it], rec_chk[it]);
    }
    println!("DONE {}", last_chk);
}
