// benchmarks/probes/saxpy.rs
#[inline(never)]
fn saxpy(x: &[f64], y: &mut [f64], k: f64) {
    for (yi, &xi) in y.iter_mut().zip(x.iter()) {
        *yi = *yi + xi * k;
    }
}
fn main() {
    let n = 16384usize;
    let x: Vec<f64> = (0..n).map(|i| (i & 7) as f64).collect();
    let mut y = vec![1.0f64; n];
    for _ in 0..3000 {
        saxpy(std::hint::black_box(&x), std::hint::black_box(&mut y), 0.5);
    }
    std::process::exit(((y[5] as i64) % 251) as i32);
}
