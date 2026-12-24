use std::hint::black_box;
use std::time::Instant;

#[inline(never)]
fn count_nl(buf: &[u8]) -> i64 {
    let mut cnt = 0i64;
    for &b in buf {
        if b == b'\n' {
            cnt += 1;
        }
    }
    cnt
}

fn main() {
    let n = 4 * 1024 * 1024usize;
    let mut buf = vec![b'a'; n];
    for i in (63..n).step_by(64) {
        buf[i] = b'\n';
    }
    let s = black_box(buf.as_slice());
    black_box(count_nl(s));

    let t0 = Instant::now();
    let mut total = 0i64;
    for _ in 0..32 {
        total += count_nl(black_box(s));
    }
    let us_per_4mb = t0.elapsed().as_micros() as i64 / 32;
    println!("{} {}", us_per_4mb, black_box(total));
}
