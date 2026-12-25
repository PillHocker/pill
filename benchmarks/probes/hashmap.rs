// benchmarks/probes/hashmap.rs
fn main() {
    let cap = 65536usize;
    let mask = 65535u64;
    let mut keys = vec![0u64; cap];
    let mut vals = vec![0u64; cap];
    let mut x: u64 = 0x9e3779b97f4a7c15;
    for _ in 0..300_000 {
        x = x.wrapping_mul(6364136223846793005).wrapping_add(1442695040888963407);
        let key = ((x >> 16) & 32767) + 1;
        let mut idx = ((key.wrapping_mul(11400714819323198485) >> 48) & mask) as usize;
        while keys[idx] != 0 && keys[idx] != key { idx = (idx + 1) & (mask as usize); }
        keys[idx] = key;
        vals[idx] = vals[idx].wrapping_add((key & 255) + 1);
    }
    let mut acc: u64 = 0;
    for _ in 0..300_000 {
        x = x.wrapping_mul(6364136223846793005).wrapping_add(1442695040888963407);
        let key = ((x >> 16) & 32767) + 1;
        let mut idx = ((key.wrapping_mul(11400714819323198485) >> 48) & mask) as usize;
        while keys[idx] != 0 && keys[idx] != key { idx = (idx + 1) & (mask as usize); }
        if keys[idx] == key { acc = acc.wrapping_add(vals[idx]); }
    }
    std::process::exit((acc % 251) as i32);
}
