// benchmarks/probes/hashmap.c
#include <stdint.h>
#include <stdlib.h>
int main(void) {
    size_t cap = 65536;
    uint64_t mask = 65535;
    uint64_t *keys = calloc(cap, sizeof(uint64_t));
    uint64_t *vals = calloc(cap, sizeof(uint64_t));
    uint64_t x = 0x9e3779b97f4a7c15ULL;
    for (int64_t k = 0; k < 300000; k++) {
        x = x * 6364136223846793005ULL + 1442695040888963407ULL;
        uint64_t key = ((x >> 16) & 32767ULL) + 1ULL;
        size_t idx = (size_t)(((key * 11400714819323198485ULL) >> 48) & mask);
        while (keys[idx] != 0 && keys[idx] != key) idx = (idx + 1) & (size_t)mask;
        keys[idx] = key;
        vals[idx] += (key & 255ULL) + 1ULL;
    }
    uint64_t acc = 0;
    for (int64_t k = 0; k < 300000; k++) {
        x = x * 6364136223846793005ULL + 1442695040888963407ULL;
        uint64_t key = ((x >> 16) & 32767ULL) + 1ULL;
        size_t idx = (size_t)(((key * 11400714819323198485ULL) >> 48) & mask);
        while (keys[idx] != 0 && keys[idx] != key) idx = (idx + 1) & (size_t)mask;
        if (keys[idx] == key) acc += vals[idx];
    }
    return (int)(acc % 251ULL);
}
