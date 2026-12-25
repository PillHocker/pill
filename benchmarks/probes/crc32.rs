// benchmarks/probes/crc32.rs
#[inline(never)]
fn crc32_buf(tab: &[u32; 256], buf: &[u8], seed: u32) -> u32 {
    let mut c = seed ^ 0xFFFF_FFFF;
    for &b in buf { c = (c >> 8) ^ tab[((c ^ (b as u32)) & 255) as usize]; }
    c ^ 0xFFFF_FFFF
}
fn main() {
    let mut tab = [0u32; 256];
    for i in 0..256u32 {
        let mut c = i;
        for _ in 0..8 { c = if (c & 1) != 0 { (c >> 1) ^ 0xEDB8_8320 } else { c >> 1 }; }
        tab[i as usize] = c;
    }
    let n = 1048576usize;
    let buf: Vec<u8> = (0..n).map(|j| ((j * 131 + 17) & 255) as u8).collect();
    let mut crc = 0u32;
    for _ in 0..24 { crc = crc32_buf(&tab, std::hint::black_box(&buf), crc); }
    std::process::exit((crc % 251) as i32);
}
