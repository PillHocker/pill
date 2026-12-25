// benchmarks/probes/tokenize.rs
#[inline(never)]
fn tokenize(s: &[u8]) -> i64 {
    let n = s.len();
    let mut i = 0usize;
    let mut toks: i64 = 0;
    while i < n {
        let c = s[i];
        if c == 32 || c == 9 || c == 10 || c == 13 {
            i += 1;
        } else if (c >= 97 && c <= 122) || (c >= 65 && c <= 90) || c == 95 {
            let mut len: i64 = 0;
            while i < n {
                let d = s[i];
                if (d >= 97 && d <= 122) || (d >= 65 && d <= 90) || (d >= 48 && d <= 57) || d == 95 {
                    i += 1;
                    len += 1;
                } else {
                    break;
                }
            }
            toks += len * 3 + 1;
        } else if c >= 48 && c <= 57 {
            let mut v: i64 = 0;
            while i < n && s[i] >= 48 && s[i] <= 57 {
                v = (v * 10 + (s[i] - 48) as i64) & 1048575;
                i += 1;
            }
            toks += v + 2;
        } else {
            i += 1;
            toks += 5;
        }
    }
    toks
}
fn main() {
    let s = b"fn compute_total(count: i64, scale_factor: i64) -> i64 {\n    var acc: i64 = 12345\n    var i: i64 = 0\n    while i < count { acc = (acc * 31 + i * 17) ^ scale_factor; i += 1 }\n    return acc + 98765\n}\n";
    let mut acc: i64 = 0;
    for _ in 0..250_000 { acc += tokenize(std::hint::black_box(s)); }
    std::process::exit((acc % 251) as i32);
}
