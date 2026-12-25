// benchmarks/probes/mix.rs
fn main() {
    let (mut a, mut b, mut c, mut d): (u64, u64, u64, u64) = (1, 2, 3, 4);
    for _ in 0..20_000_000 {
        a = a.wrapping_add(b);
        d = (d ^ a).rotate_left(32);
        c = c.wrapping_add(d);
        b = (b ^ c).rotate_left(24);
        a = a.wrapping_add(b);
        d = (d ^ a).rotate_left(16);
        c = c.wrapping_add(d);
        b = (b ^ c).rotate_left(63);
    }
    std::process::exit(((a ^ b ^ c ^ d) & 127) as i32);
}
