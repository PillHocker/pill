use std::hint::black_box;
use std::process::exit;

#[derive(Clone, Copy)]
struct Node {
    val: i64,
    next: usize,
    alt: usize,
    _gen: i64,
}

fn main() {
    const N: usize = 16384;
    const MASK: usize = N - 1;
    let mut nodes = vec![Node { val: 0, next: 0, alt: 0, _gen: 0 }; N];
    for i in 0..N {
        nodes[i] = Node {
            val: (i & 255) as i64,
            next: (i.wrapping_mul(1103515245).wrapping_add(12345)) & MASK,
            alt: (i.wrapping_mul(214013).wrapping_add(2531011)) & MASK,
            _gen: i as i64,
        };
    }
    let nodes = black_box(nodes.as_slice());
    let mut acc = 0i64;
    for round in 0..20usize {
        for s in 0..2000usize {
            let mut cur = (s * 37 + round) & MASK;
            for _ in 0..256 {
                let v = nodes[cur].val;
                acc += v;
                if (v & 1) == 0 {
                    cur = nodes[cur].next;
                } else {
                    cur = nodes[cur].alt;
                }
            }
        }
    }
    exit((acc % 251) as i32);
}
