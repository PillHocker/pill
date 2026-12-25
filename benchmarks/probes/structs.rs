// benchmarks/probes/structs.rs
#[derive(Clone, Copy)]
struct V3 { x: u64, y: u64, z: u64 }
fn add(a: V3, b: V3) -> V3 {
    V3 { x: a.x.wrapping_add(b.x), y: a.y.wrapping_add(b.y), z: a.z.wrapping_add(b.z) }
}
fn cross(a: V3, b: V3) -> V3 {
    V3 {
        x: a.y.wrapping_mul(b.z).wrapping_sub(a.z.wrapping_mul(b.y)),
        y: a.z.wrapping_mul(b.x).wrapping_sub(a.x.wrapping_mul(b.z)),
        z: a.x.wrapping_mul(b.y).wrapping_sub(a.y.wrapping_mul(b.x)),
    }
}
fn main() {
    let mut p = V3 { x: 1, y: 2, z: 3 };
    let q = V3 { x: 3, y: 2, z: 2 };
    for _ in 0..10_000_000 { p = add(cross(p, q), q); }
    std::process::exit(((p.x ^ p.y.wrapping_mul(3) ^ p.z.wrapping_mul(5)) & 127) as i32);
}
