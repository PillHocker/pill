// benchmarks/probes/base64.rs
#[inline(never)]
fn b64_encode(src: &[u8], dst: &mut [u8], tab: &[u8]) -> usize {
    let (n, mut i, mut o) = (src.len(), 0usize, 0usize);
    while i + 2 < n {
        let v = ((src[i] as u32) << 16) | ((src[i + 1] as u32) << 8) | (src[i + 2] as u32);
        dst[o] = tab[((v >> 18) & 63) as usize];
        dst[o + 1] = tab[((v >> 12) & 63) as usize];
        dst[o + 2] = tab[((v >> 6) & 63) as usize];
        dst[o + 3] = tab[(v & 63) as usize];
        i += 3; o += 4;
    }
    o
}
#[inline(never)]
fn b64_decode(src: &[u8], dst: &mut [u8], rev: &[u8]) -> usize {
    let (n, mut i, mut o) = (src.len(), 0usize, 0usize);
    while i + 3 < n {
        let v = ((rev[src[i] as usize] as u32) << 18) | ((rev[src[i + 1] as usize] as u32) << 12)
            | ((rev[src[i + 2] as usize] as u32) << 6) | (rev[src[i + 3] as usize] as u32);
        dst[o] = ((v >> 16) & 255) as u8;
        dst[o + 1] = ((v >> 8) & 255) as u8;
        dst[o + 2] = (v & 255) as u8;
        i += 4; o += 3;
    }
    o
}
fn main() {
    let tab = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut rev = [0u8; 256];
    for i in 0..64 { rev[tab[i] as usize] = i as u8; }
    let n = 196608usize;
    let src: Vec<u8> = (0..n).map(|i| ((i * 37 + 13) & 255) as u8).collect();
    let mut enc = vec![0u8; n * 2];
    let mut dec = vec![0u8; n];
    let mut acc: u64 = 0;
    for r in 0..40usize {
        let elen = b64_encode(std::hint::black_box(&src), &mut enc, tab);
        let dlen = b64_decode(&enc[..elen], &mut dec, &rev);
        acc += enc[r & 1023] as u64 + dec[dlen - 1] as u64;
    }
    if dec != src { std::process::exit(1); }
    std::process::exit((acc % 251) as i32);
}
