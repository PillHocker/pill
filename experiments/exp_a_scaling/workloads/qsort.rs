// experiments/exp_a_scaling/workloads/qsort.rs: scaled Hoare quicksort on i64 (base: 1,000,000 elems)
use std::hint::black_box;
use std::time::Instant;

fn init_array(a: &mut [i64], seed: u64) {
    let mut x: u64 = 88172645463325252u64.wrapping_add(seed);
    for slot in a.iter_mut() {
        x = x.wrapping_mul(6364136).wrapping_add(1013904223) & 1152921504606846975;
        *slot = x as i64;
    }
}

#[inline(never)]
fn qs(a: &mut [i64], lo: isize, hi: isize) {
    if lo >= hi {
        return;
    }
    let p = a[((lo + hi) >> 1) as usize];
    let (mut i, mut j) = (lo, hi);
    while i <= j {
        while a[i as usize] < p {
            i += 1;
        }
        while a[j as usize] > p {
            j -= 1;
        }
        if i <= j {
            a.swap(i as usize, j as usize);
            i += 1;
            j -= 1;
        }
    }
    qs(a, lo, j);
    qs(a, i, hi);
}

fn verify_and_chk(a: &[i64]) -> u64 {
    let n = a.len();
    for i in 1..n {
        if a[i - 1] > a[i] {
            std::process::exit(99);
        }
    }
    (a[0] as u64)
        ^ ((a[n / 4] as u64) << 1)
        ^ ((a[n / 2] as u64) << 2)
        ^ ((a[(3 * n) / 4] as u64) << 3)
        ^ (a[n - 1] as u64)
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
    let n = ((1_000_000u64 * num) / den) as usize;
    let mut a = Vec::<i64>::new();
    if a.try_reserve_exact(n).is_err() {
        std::process::exit(42);
    }
    a.resize(n, 0);
    init_array(&mut a, seed);
    let setup_ns = s0.elapsed().as_nanos() as i64;

    let mut last_chk: u64 = 0;
    for _ in 0..warmup {
        init_array(&mut a, seed);
        qs(black_box(&mut a), 0, (n - 1) as isize);
        last_chk = verify_and_chk(black_box(&a));
    }

    for it in 0..(iters as usize) {
        init_array(&mut a, seed);
        let t0 = Instant::now();
        qs(black_box(&mut a), 0, (n - 1) as isize);
        let dt = t0.elapsed().as_nanos() as i64;
        let chk = verify_and_chk(black_box(&a));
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
