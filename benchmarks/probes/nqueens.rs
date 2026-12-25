// benchmarks/probes/nqueens.rs
fn solve(all: i64, cols: i64, d1: i64, d2: i64) -> i64 {
    if cols == all { return 1; }
    let mut free = all & !(cols | d1 | d2);
    let mut c: i64 = 0;
    while free != 0 {
        let bit = free & -free;
        free ^= bit;
        c += solve(all, cols | bit, (d1 | bit) << 1, (d2 | bit) >> 1);
    }
    c
}
fn main() {
    std::process::exit((solve(4095, 0, 0, 0) % 251) as i32);
}
