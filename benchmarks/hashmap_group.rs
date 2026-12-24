use std::collections::HashMap;
use std::hint::black_box;
use std::time::Instant;

#[inline]
fn splitmix64(key: i64) -> usize {
    let mut x = key as u64;
    x = (x ^ (x >> 30)).wrapping_mul(0xBF58476D1CE4E5B9);
    x = (x ^ (x >> 27)).wrapping_mul(0x94D049BB133111EB);
    x ^= x >> 31;
    x as usize
}

#[derive(Clone, Copy)]
struct Entry {
    key: i64,
    val: i64,
    state: i64,
}

struct OpenMap {
    entries: Vec<Entry>,
}

impl OpenMap {
    fn new(cap: usize) -> Self {
        Self { entries: vec![Entry { key: 0, val: 0, state: 0 }; cap] }
    }
    fn get(&self, key: i64) -> i64 {
        let mask = self.entries.len() - 1;
        let mut idx = splitmix64(key) & mask;
        for _ in 0..self.entries.len() {
            let e = self.entries[idx];
            if e.state == 0 { return 0; }
            if e.state == 1 && e.key == key { return e.val; }
            idx = (idx + 1) & mask;
        }
        0
    }
    fn set(&mut self, key: i64, val: i64) {
        let mask = self.entries.len() - 1;
        let mut idx = splitmix64(key) & mask;
        for _ in 0..self.entries.len() {
            let st = self.entries[idx].state;
            if st == 0 || (st == 1 && self.entries[idx].key == key) {
                self.entries[idx] = Entry { key, val, state: 1 };
                return;
            }
            idx = (idx + 1) & mask;
        }
    }
}

fn main() {
    let mode = std::env::args().nth(1).unwrap_or_else(|| "std".to_string());
    if mode == "open" {
        let mut hm = OpenMap::new(32768);
        let t0 = Instant::now();
        for r in 0..20i64 {
            for i in 0..100000i64 {
                let k = (i * 7919 + r * 31) % 16384;
                let cur = hm.get(k);
                hm.set(k, cur + 1);
            }
        }
        let us = t0.elapsed().as_micros() as i64;
        let mut sum = 0i64;
        for k in 0..16384i64 { sum += hm.get(k); }
        println!("{} {}", us, black_box(sum));
    } else {
        let mut hm: HashMap<i64, i64> = HashMap::with_capacity(32768);
        let t0 = Instant::now();
        for r in 0..20i64 {
            for i in 0..100000i64 {
                let k = (i * 7919 + r * 31) % 16384;
                let cur = *hm.get(&k).unwrap_or(&0);
                hm.insert(k, cur + 1);
            }
        }
        let us = t0.elapsed().as_micros() as i64;
        let mut sum = 0i64;
        for k in 0..16384i64 { sum += *hm.get(&k).unwrap_or(&0); }
        println!("{} {}", us, black_box(sum));
    }
}
