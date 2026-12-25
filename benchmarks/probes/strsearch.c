// benchmarks/probes/strsearch.c
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
__attribute__((noinline)) static int64_t search_bmh(const uint8_t *hay, size_t n, const uint8_t *pat, size_t m, const size_t *skip) {
    int64_t count = 0;
    size_t i = 0, last = m - 1;
    while (i + m <= n) {
        size_t j = last;
        while (hay[i + j] == pat[j]) {
            if (j == 0) { count++; break; }
            j--;
        }
        i += skip[hay[i + last]];
    }
    return count;
}
int main(void) {
    size_t n = 1048576;
    uint8_t *hay = malloc(n);
    for (size_t i = 0; i < n; i++) hay[i] = (uint8_t)(97 + ((i * 7 + (i >> 5)) & 15));
    const uint8_t *pat = (const uint8_t *)"abcdefgh";
    size_t m = 8;
    for (size_t i = 0; i + m < n; i += 257) memcpy(hay + i, pat, m);
    size_t skip[256];
    for (size_t i = 0; i < 256; i++) skip[i] = m;
    for (size_t i = 0; i + 1 < m; i++) skip[pat[i]] = m - 1 - i;
    int64_t acc = 0;
    for (int r = 0; r < 40; r++) acc += search_bmh(hay, n, pat, m, skip);
    return (int)(acc % 251);
}
