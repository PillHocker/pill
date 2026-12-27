// experiments/exp_a_scaling/workloads/http_parse.rs: scaled HTTP/1.1 request parser (base: 500,000 requests)
use std::hint::black_box;
use std::time::Instant;

#[inline(never)]
fn parse_http(w: &[u8]) -> i64 {
    let n = w.len();
    let mut i = 0usize;
    let (mut m, mut p, mut h, mut b): (i64, i64, i64, i64) = (0, 0, 0, 0);
    while i < n && w[i] != b' ' {
        m += 1;
        i += 1;
    }
    if i < n {
        i += 1;
    }
    while i < n && w[i] != b' ' {
        p += 1;
        i += 1;
    }
    if i < n {
        i += 1;
    }
    while i + 1 < n && !(w[i] == b'\r' && w[i + 1] == b'\n') {
        i += 1;
    }
    i += 2;
    while i + 1 < n {
        if w[i] == b'\r' && w[i + 1] == b'\n' {
            break;
        }
        h += 1;
        while i + 1 < n && !(w[i] == b'\r' && w[i + 1] == b'\n') {
            b += 1;
            i += 1;
        }
        i += 2;
    }
    m + p + h * 17 + b
}

fn arg_u64(args: &[String], idx: usize, defv: u64) -> u64 {
    args.get(idx).and_then(|s| s.parse::<u64>().ok()).unwrap_or(defv)
}

fn main() {
    let args: Vec<String> = std::env::args().collect();
    let num = arg_u64(&args, 1, 1);
    let den = arg_u64(&args, 2, 1);
    let warmup = arg_u64(&args, 3, 0);
    let iters = arg_u64(&args, 4, 1);
    let seed = arg_u64(&args, 5, 0);
    if den == 0 {
        std::process::exit(2);
    }

    let rec_n = iters.max(1) as usize;
    let mut rec_ns = vec![0i64; rec_n];
    let mut rec_chk = vec![0u64; rec_n];

    let s0 = Instant::now();
    let mut req = b"GET /api/v1/items?limit=50&offset=100 HTTP/1.1\r\nHost: api.example.com\r\nUser-Agent: pill-bench/0.1\r\nAccept: application/json\r\nConnection: keep-alive\r\nX-Request-Id: 9f8e7d6c5b4a3210\r\n\r\n".to_vec();
    if seed != 0 {
        let idx = req.len() - 5;
        req[idx] = b'0' + (seed % 10) as u8;
    }
    let n_reqs = ((500_000u64 * num) / den) as i64;
    let setup_ns = s0.elapsed().as_nanos() as i64;

    let mut last_chk: u64 = 0;
    for _ in 0..warmup {
        let mut acc: i64 = 0;
        for _ in 0..n_reqs {
            acc += parse_http(black_box(&req));
        }
        last_chk = black_box(acc) as u64;
    }

    for it in 0..(iters as usize) {
        let t0 = Instant::now();
        let mut acc: i64 = 0;
        for _ in 0..n_reqs {
            acc += parse_http(black_box(&req));
        }
        acc = black_box(acc);
        let dt = t0.elapsed().as_nanos() as i64;
        rec_ns[it] = dt;
        rec_chk[it] = acc as u64;
        last_chk = acc as u64;
    }

    println!("SETUP_NS {}", setup_ns);
    for it in 0..(iters as usize) {
        println!("ITER {} {} {}", it, rec_ns[it], rec_chk[it]);
    }
    println!("DONE {}", last_chk);
}
