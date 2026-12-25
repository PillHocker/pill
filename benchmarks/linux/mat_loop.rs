// benchmarks/linux/mat_loop.rs
fn main() {
    let er = std::hint::black_box(200i64);
    let ei = std::hint::black_box(256i64);
    let ej = std::hint::black_box(256i64);
    let mut acc: i64 = 0;
    for r in 0..er {
        for i in 0..ei {
            for j in 0..ej {
                let a = (i * 3 + r) & 127;
                let b = (j * 5 + r) & 127;
                acc += a * b + (a ^ b);
            }
        }
    }
    std::process::exit((acc % 251) as i32);
}
