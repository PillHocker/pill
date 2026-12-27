// experiments/exp_a_scaling/workloads/nbody.rs: scaled softened N-body integration (base: 32 bodies, 2,500 steps)
use std::hint::black_box;
use std::time::Instant;

fn init_bodies(px: &mut [f64], py: &mut [f64], vx: &mut [f64], vy: &mut [f64], seed: u64) {
    let n = px.len();
    for i in 0..n {
        px[i] = i as f64 * 0.5 - 4.0;
        py[i] = (((i as u64).wrapping_mul(5).wrapping_add(seed)) & 15) as f64 * 0.25 - 2.0;
        vx[i] = 0.0;
        vy[i] = 0.0;
    }
}

#[inline(never)]
fn step(px: &mut [f64], py: &mut [f64], vx: &mut [f64], vy: &mut [f64], dt: f64) {
    let n = px.len();
    for i in 0..n {
        let (xi, yi) = (px[i], py[i]);
        let (mut fx, mut fy) = (0.0f64, 0.0f64);
        for j in 0..n {
            if j != i {
                let dx = px[j] - xi;
                let dy = py[j] - yi;
                let d2 = dx * dx + dy * dy + 0.01;
                let inv = 1.0 / (d2 * d2);
                fx = fx + dx * inv;
                fy = fy + dy * inv;
            }
        }
        vx[i] = vx[i] + fx * dt;
        vy[i] = vy[i] + fy * dt;
    }
    for i in 0..n {
        px[i] = px[i] + vx[i] * dt;
        py[i] = py[i] + vy[i] * dt;
    }
}

fn energy_chk(px: &[f64], py: &[f64]) -> u64 {
    let mut e = 0.0f64;
    for i in 0..px.len() {
        e = e + px[i] * px[i] + py[i] * py[i];
    }
    ((e * 100.0) as i64) as u64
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
    let n = ((32u64 * num) / den) as usize;
    let mut px = vec![0.0f64; n];
    let mut py = vec![0.0f64; n];
    let mut vx = vec![0.0f64; n];
    let mut vy = vec![0.0f64; n];
    init_bodies(&mut px, &mut py, &mut vx, &mut vy, seed);
    let setup_ns = s0.elapsed().as_nanos() as i64;

    let mut last_chk: u64 = 0;
    for _ in 0..warmup {
        init_bodies(&mut px, &mut py, &mut vx, &mut vy, seed);
        for _ in 0..2500 {
            step(
                black_box(&mut px),
                black_box(&mut py),
                black_box(&mut vx),
                black_box(&mut vy),
                0.001,
            );
        }
        last_chk = energy_chk(black_box(&px), black_box(&py));
    }

    for it in 0..(iters as usize) {
        init_bodies(&mut px, &mut py, &mut vx, &mut vy, seed);
        let t0 = Instant::now();
        for _ in 0..2500 {
            step(
                black_box(&mut px),
                black_box(&mut py),
                black_box(&mut vx),
                black_box(&mut vy),
                0.001,
            );
        }
        let dt = t0.elapsed().as_nanos() as i64;
        let chk = energy_chk(black_box(&px), black_box(&py));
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
