// benchmarks/probes/bintree.rs
#[derive(Clone, Copy)]
struct TreeNode { key: i64, left: i32, right: i32 }
fn tree_sum(nodes: &[TreeNode], idx: i32, depth: i64) -> i64 {
    if idx < 0 { return 0; }
    let nd = nodes[idx as usize];
    nd.key.wrapping_mul(depth)
        .wrapping_add(tree_sum(nodes, nd.left, depth + 1))
        .wrapping_add(tree_sum(nodes, nd.right, depth + 1))
}
fn main() {
    let n = 120_000usize;
    let mut nodes = vec![TreeNode { key: 0, left: -1, right: -1 }; n];
    let mut x: u64 = 12345678901234567;
    nodes[0] = TreeNode { key: 500_000, left: -1, right: -1 };
    for count in 1..n {
        x = x.wrapping_mul(6364136223846793005).wrapping_add(1442695040888963407);
        let key = ((x >> 20) & 1048575) as i64;
        nodes[count] = TreeNode { key, left: -1, right: -1 };
        let mut cur = 0usize;
        loop {
            if key < nodes[cur].key {
                if nodes[cur].left < 0 { nodes[cur].left = count as i32; break; }
                cur = nodes[cur].left as usize;
            } else {
                if nodes[cur].right < 0 { nodes[cur].right = count as i32; break; }
                cur = nodes[cur].right as usize;
            }
        }
    }
    let mut acc: u64 = 0;
    for _ in 0..4 { acc = acc.wrapping_add(tree_sum(std::hint::black_box(&nodes), 0, 1) as u64); }
    std::process::exit((acc % 251) as i32);
}
