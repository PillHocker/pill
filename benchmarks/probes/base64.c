// benchmarks/probes/base64.c
#include <stdint.h>
#include <stdlib.h>
__attribute__((noinline)) static size_t b64_encode(const uint8_t *restrict src, size_t n, uint8_t *restrict dst, const uint8_t *restrict tab) {
    size_t i = 0, o = 0;
    while (i + 2 < n) {
        uint32_t v = ((uint32_t)src[i] << 16) | ((uint32_t)src[i + 1] << 8) | (uint32_t)src[i + 2];
        dst[o] = tab[(v >> 18) & 63];
        dst[o + 1] = tab[(v >> 12) & 63];
        dst[o + 2] = tab[(v >> 6) & 63];
        dst[o + 3] = tab[v & 63];
        i += 3; o += 4;
    }
    return o;
}
__attribute__((noinline)) static size_t b64_decode(const uint8_t *restrict src, size_t n, uint8_t *restrict dst, const uint8_t *restrict rev) {
    size_t i = 0, o = 0;
    while (i + 3 < n) {
        uint32_t v = ((uint32_t)rev[src[i]] << 18) | ((uint32_t)rev[src[i + 1]] << 12) | ((uint32_t)rev[src[i + 2]] << 6) | (uint32_t)rev[src[i + 3]];
        dst[o] = (uint8_t)((v >> 16) & 255);
        dst[o + 1] = (uint8_t)((v >> 8) & 255);
        dst[o + 2] = (uint8_t)(v & 255);
        i += 4; o += 3;
    }
    return o;
}
int main(void) {
    const uint8_t *tab = (const uint8_t *)"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    uint8_t rev[256] = {0};
    for (size_t i = 0; i < 64; i++) rev[tab[i]] = (uint8_t)i;
    size_t n = 196608;
    uint8_t *src = malloc(n), *enc = malloc(n * 2), *dec = malloc(n);
    for (size_t i = 0; i < n; i++) src[i] = (uint8_t)((i * 37 + 13) & 255);
    uint64_t acc = 0;
    for (int64_t r = 0; r < 40; r++) {
        size_t elen = b64_encode(src, n, enc, tab);
        size_t dlen = b64_decode(enc, elen, dec, rev);
        acc += (uint64_t)enc[r & 1023] + (uint64_t)dec[dlen - 1];
    }
    for (size_t i = 0; i < n; i++) if (dec[i] != src[i]) return 1;
    return (int)(acc % 251ULL);
}
