// benchmarks/probes/nbody.rs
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
fn main() {
    let n = 32usize;
    let mut px: Vec<f64> = (0..n).map(|i| i as f64 * 0.5 - 4.0).collect();
    let mut py: Vec<f64> = (0..n).map(|i| ((i * 5) & 15) as f64 * 0.25 - 2.0).collect();
    let mut vx = vec![0.0f64; n];
    let mut vy = vec![0.0f64; n];
    for _ in 0..2500 {
        step(std::hint::black_box(&mut px), std::hint::black_box(&mut py), std::hint::black_box(&mut vx), std::hint::black_box(&mut vy), 0.001);
    }
    let mut e = 0.0f64;
    for i in 0..n { e = e + px[i] * px[i] + py[i] * py[i]; }
    std::process::exit((((e * 100.0) as i64) % 251) as i32);
}
