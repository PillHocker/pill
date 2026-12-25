// benchmarks/linux/simd_dot.rs
#[inline(never)]
fn dot(x: &[i32], y: &[i32]) -> i64 {
    let mut s: i32 = 0;
    for (&a, &b) in x.iter().zip(y.iter()) { s = s.wrapping_add(a.wrapping_mul(b)); }
    s as i64
}
fn main() {
    let n = 16384usize;
    let x: Vec<i32> = (0..n).map(|i| ((i * 3 + 1) & 31) as i32).collect();
    let y: Vec<i32> = (0..n).map(|i| ((i * 5 + 2) & 31) as i32).collect();
    let mut acc: i64 = 0;
    for _ in 0..2000 { acc += dot(std::hint::black_box(&x), std::hint::black_box(&y)); }
    std::process::exit((acc % 251) as i32);
}
