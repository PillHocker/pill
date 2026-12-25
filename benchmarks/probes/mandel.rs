// benchmarks/probes/mandel.rs
fn iters(cr: f64, ci: f64) -> i64 {
    let (mut zr, mut zi) = (0.0f64, 0.0f64);
    for n in 0..200i64 {
        let r2 = zr * zr;
        let i2 = zi * zi;
        if r2 + i2 > 4.0 { return n; }
        zi = 2.0 * zr * zi + ci;
        zr = r2 - i2 + cr;
    }
    200
}
fn main() {
    let mut t: i64 = 0;
    for y in 0..400i64 {
        for x in 0..400i64 {
            t += iters(x as f64 * 0.0075 - 2.0, y as f64 * 0.0075 - 1.5);
        }
    }
    std::process::exit((t % 251) as i32);
}
