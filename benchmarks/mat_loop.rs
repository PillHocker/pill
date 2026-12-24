use std::hint::black_box;
use std::process::exit;

fn main() {
    let mut acc = 0i64;
    let limit_r = black_box(200i64);
    let limit_i = black_box(256i64);
    let limit_j = black_box(256i64);
    for r in 0..limit_r {
        for i in 0..limit_i {
            for j in 0..limit_j {
                let a = (i * 3 + r) & 127;
                let b = (j * 5 + r) & 127;
                acc += a * b + (a ^ b);
            }
        }
    }
    exit((acc % 251) as i32);
}
