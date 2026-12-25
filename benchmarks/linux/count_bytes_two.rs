// benchmarks/linux/count_bytes_two.rs
#[inline(never)]
fn count_nl(b: &[u8]) -> i64 {
    let mut c: i64 = 0;
    for &x in b { if x == 10 || x == 13 { c += 1; } }
    c
}
fn main() {
    let n = 4 * 1024 * 1024usize;
    let b: Vec<u8> = (0..n).map(|i| if i % 64 == 63 { b'\n' } else { b'a' }).collect();
    let mut t: i64 = 0;
    for _ in 0..32 { t += count_nl(std::hint::black_box(&b)); }
    std::process::exit((t % 251) as i32);
}
