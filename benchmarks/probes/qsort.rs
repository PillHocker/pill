// benchmarks/probes/qsort.rs
fn qs(a: &mut [i64], lo: isize, hi: isize) {
    if lo >= hi { return; }
    let p = a[((lo + hi) >> 1) as usize];
    let (mut i, mut j) = (lo, hi);
    while i <= j {
        while a[i as usize] < p { i += 1; }
        while a[j as usize] > p { j -= 1; }
        if i <= j {
            a.swap(i as usize, j as usize);
            i += 1;
            j -= 1;
        }
    }
    qs(a, lo, j);
    qs(a, i, hi);
}
fn main() {
    let n: usize = 1_000_000;
    let mut a = Vec::with_capacity(n);
    let mut x: u64 = 88172645463325252;
    for _ in 0..n {
        x = x.wrapping_mul(6364136).wrapping_add(1013904223) & 1152921504606846975;
        a.push(x as i64);
    }
    qs(&mut a, 0, (n - 1) as isize);
    for i in 1..n {
        if a[i - 1] > a[i] { std::process::exit(1); }
    }
    std::process::exit(((a[0] ^ a[n / 2] ^ a[n - 1]) & 127) as i32);
}
