// benchmarks/linux/http_parse.rs
#[inline(never)]
fn parse(w: &[u8]) -> i64 {
    let n = w.len();
    let mut i = 0usize;
    let (mut m, mut p, mut h, mut b): (i64, i64, i64, i64) = (0, 0, 0, 0);
    while i < n && w[i] != b' ' { m += 1; i += 1; }
    if i < n { i += 1; }
    while i < n && w[i] != b' ' { p += 1; i += 1; }
    if i < n { i += 1; }
    while i + 1 < n && !(w[i] == b'\r' && w[i + 1] == b'\n') { i += 1; }
    i += 2;
    while i + 1 < n {
        if w[i] == b'\r' && w[i + 1] == b'\n' { break; }
        h += 1;
        while i + 1 < n && !(w[i] == b'\r' && w[i + 1] == b'\n') { b += 1; i += 1; }
        i += 2;
    }
    m + p + h * 17 + b
}
fn main() {
    let s = b"GET /api/v1/items?limit=50&offset=100 HTTP/1.1\r\nHost: api.example.com\r\nUser-Agent: pill-bench/0.1\r\nAccept: application/json\r\nConnection: keep-alive\r\nX-Request-Id: 9f8e7d6c5b4a3210\r\n\r\n";
    let mut acc: i64 = 0;
    for _ in 0..500_000 { acc += parse(std::hint::black_box(s)); }
    std::process::exit((acc % 251) as i32);
}
