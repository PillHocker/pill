// benchmarks/linux/fib_xor.rs
fn fib(n: i64) -> i64 { if n < 2 { n } else { (fib(n - 1) ^ 1) + fib(n - 2) } }
fn main() { std::process::exit((fib(std::hint::black_box(38)) % 251) as i32); }
