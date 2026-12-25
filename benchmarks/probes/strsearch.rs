// benchmarks/probes/strsearch.rs
#[inline(never)]
fn search_bmh(hay: &[u8], pat: &[u8], skip: &[usize; 256]) -> i64 {
    let (n, m) = (hay.len(), pat.len());
    let last = m - 1;
    let mut count: i64 = 0;
    let mut i = 0usize;
    while i + m <= n {
        let mut j = last;
        while hay[i + j] == pat[j] {
            if j == 0 { count += 1; break; }
            j -= 1;
        }
        i += skip[hay[i + last] as usize];
    }
    count
}
fn main() {
    let n = 1048576usize;
    let mut hay: Vec<u8> = (0..n).map(|i| (97 + ((i * 7 + (i >> 5)) & 15)) as u8).collect();
    let pat = b"abcdefgh";
    let m = pat.len();
    let mut p = 0usize;
    while p + m < n { hay[p..p + m].copy_from_slice(pat); p += 257; }
    let mut skip = [m; 256];
    for i in 0..m - 1 { skip[pat[i] as usize] = m - 1 - i; }
    let mut acc: i64 = 0;
    for _ in 0..40 { acc += search_bmh(std::hint::black_box(&hay), pat, &skip); }
    std::process::exit((acc % 251) as i32);
}
