// benchmarks/probes/collatz.rs
fn main() {
    let mut best: i64 = 0;
    for n in 1..300_000i64 {
        let mut x = n;
        let mut s: i64 = 0;
        while x != 1 {
            if (x & 1) == 0 { x /= 2; } else { x = x * 3 + 1; }
            s += 1;
        }
        if s > best { best = s; }
    }
    std::process::exit((best % 251) as i32);
}
