use std::hint::black_box;
use std::process::exit;

fn parse_http(raw: &[u8]) -> i64 {
    let mut i = 0usize;
    let n = raw.len();
    let mut method_len = 0i64;
    while i < n && raw[i] != b' ' {
        method_len += 1;
        i += 1;
    }
    if i < n {
        i += 1;
    }
    let mut path_len = 0i64;
    while i < n && raw[i] != b' ' {
        path_len += 1;
        i += 1;
    }
    if i < n {
        i += 1;
    }
    while i + 1 < n && !(raw[i] == b'\r' && raw[i + 1] == b'\n') {
        i += 1;
    }
    i += 2;
    let mut headers = 0i64;
    let mut hbytes = 0i64;
    while i + 1 < n {
        if raw[i] == b'\r' && raw[i + 1] == b'\n' {
            break;
        }
        headers += 1;
        while i + 1 < n && !(raw[i] == b'\r' && raw[i + 1] == b'\n') {
            hbytes += 1;
            i += 1;
        }
        i += 2;
    }
    method_len + path_len + headers * 17 + hbytes
}

fn main() {
    let req = black_box(b"GET /api/v1/items?limit=50&offset=100 HTTP/1.1\r\nHost: api.example.com\r\nUser-Agent: pill-bench/0.1\r\nAccept: application/json\r\nConnection: keep-alive\r\nX-Request-Id: 9f8e7d6c5b4a3210\r\n\r\n".as_slice());
    let mut acc = 0i64;
    for _ in 0..500_000 {
        acc += parse_http(black_box(req));
    }
    exit((acc % 251) as i32);
}
