// benchmarks/probes/crc32.c
#include <stdint.h>
#include <stdlib.h>
__attribute__((noinline)) static uint32_t crc32_buf(const uint32_t *tab, const uint8_t *buf, size_t n, uint32_t seed) {
    uint32_t c = seed ^ 0xFFFFFFFFU;
    for (size_t i = 0; i < n; i++) {
        c = (c >> 8) ^ tab[(c ^ (uint32_t)buf[i]) & 255U];
    }
    return c ^ 0xFFFFFFFFU;
}
int main(void) {
    uint32_t tab[256];
    for (uint32_t i = 0; i < 256; i++) {
        uint32_t c = i;
        for (int b = 0; b < 8; b++) c = (c & 1) ? ((c >> 1) ^ 0xEDB88320U) : (c >> 1);
        tab[i] = c;
    }
    size_t n = 1048576;
    uint8_t *buf = malloc(n);
    for (size_t j = 0; j < n; j++) buf[j] = (uint8_t)((j * 131 + 17) & 255);
    uint32_t crc = 0;
    for (int r = 0; r < 24; r++) crc = crc32_buf(tab, buf, n, crc);
    return (int)(crc % 251U);
}
