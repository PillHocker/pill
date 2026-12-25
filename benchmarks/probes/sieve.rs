// benchmarks/probes/sieve.rs
#[inline(never)]
fn sieve(p: &mut [u8]) -> i64 {
    let n = p.len();
    for x in p.iter_mut() { *x = 1; }
    let mut k = 2usize;
    while k * k < n {
        if p[k] != 0 {
            let mut j = k * k;
            while j < n { p[j] = 0; j += k; }
        }
        k += 1;
    }
    let mut c: i64 = 0;
    for &v in &p[2..n] { c += v as i64; }
    c
}
fn main() {
    let n = 4_000_000usize;
    let mut p = vec![0u8; n];
    let mut t: i64 = 0;
    for _ in 0..6 { t += sieve(std::hint::black_box(&mut p)); }
    std::process::exit((t % 251) as i32);
}
