// benchmarks/linux/arena_graph.rs
#[derive(Clone, Copy)]
struct Node { val: i64, next: usize, alt: usize, _gen: i64 }
#[inline(never)]
fn walk(nodes: &[Node]) -> i64 {
    let mask = 16383usize;
    let mut acc: i64 = 0;
    for round in 0..20usize {
        for s in 0..2000usize {
            let mut cur = (s * 37 + round) & mask;
            for _ in 0..256 {
                let n = nodes[cur];
                acc += n.val;
                cur = if (n.val & 1) == 0 { n.next } else { n.alt };
            }
        }
    }
    acc
}
fn main() {
    let n = 16384usize;
    let mask = n - 1;
    let nodes: Vec<Node> = (0..n).map(|i| Node {
        val: (i & 255) as i64,
        next: i.wrapping_mul(1103515245).wrapping_add(12345) & mask,
        alt: i.wrapping_mul(214013).wrapping_add(2531011) & mask,
        _gen: i as i64,
    }).collect();
    std::process::exit((walk(std::hint::black_box(&nodes)) % 251) as i32);
}
