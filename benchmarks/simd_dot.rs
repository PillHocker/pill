use std::hint::black_box;
use std::process::exit;

fn dot_round(xs: &[i32], ys: &[i32]) -> i64 {
    let mut sum = 0i32;
    for i in 0..xs.len() {
        sum = sum.wrapping_add(xs[i].wrapping_mul(ys[i]));
    }
    sum as i64
}

fn main() {
    const N: usize = 16384;
    let mut xs = vec![0i32; N];
    let mut ys = vec![0i32; N];
    for i in 0..N {
        xs[i] = ((i * 3 + 1) & 31) as i32;
        ys[i] = ((i * 5 + 2) & 31) as i32;
    }
    let xs = black_box(xs.as_slice());
    let ys = black_box(ys.as_slice());
    let mut acc = 0i64;
    for _ in 0..2000 {
        acc += dot_round(black_box(xs), black_box(ys));
    }
    exit((acc % 251) as i32);
}
