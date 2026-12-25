// benchmarks/probes/matmul.rs
#[inline(never)]
fn matmul(a: &[f64], b: &[f64], c: &mut [f64], n: usize) {
    for i in 0..n {
        for j in 0..n { c[i * n + j] = 0.0; }
        for k in 0..n {
            let aik = a[i * n + k];
            let bo = k * n;
            let co = i * n;
            for j in 0..n { c[co + j] = c[co + j] + aik * b[bo + j]; }
        }
    }
}
fn main() {
    let n = 128usize;
    let a: Vec<f64> = (0..n * n).map(|i| ((i * 7 + 3) & 31) as f64 * 0.125).collect();
    let b: Vec<f64> = (0..n * n).map(|i| ((i * 11 + 5) & 31) as f64 * 0.125).collect();
    let mut c = vec![0.0f64; n * n];
    for _ in 0..4 { matmul(std::hint::black_box(&a), std::hint::black_box(&b), std::hint::black_box(&mut c), n); }
    let mut sum = 0.0f64;
    for &v in &c { sum = sum + v; }
    std::process::exit(((sum as i64) % 251) as i32);
}
