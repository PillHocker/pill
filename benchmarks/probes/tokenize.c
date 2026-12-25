// benchmarks/probes/tokenize.c
#include <stdint.h>
#include <string.h>
__attribute__((noinline)) static int64_t tokenize(const uint8_t *s, size_t n) {
    size_t i = 0;
    int64_t toks = 0;
    while (i < n) {
        uint8_t c = s[i];
        if (c == 32 || c == 9 || c == 10 || c == 13) {
            i++;
        } else if ((c >= 97 && c <= 122) || (c >= 65 && c <= 90) || c == 95) {
            int64_t len = 0;
            while (i < n) {
                uint8_t d = s[i];
                if ((d >= 97 && d <= 122) || (d >= 65 && d <= 90) || (d >= 48 && d <= 57) || d == 95) {
                    i++;
                    len++;
                } else {
                    break;
                }
            }
            toks += len * 3 + 1;
        } else if (c >= 48 && c <= 57) {
            int64_t v = 0;
            while (i < n && s[i] >= 48 && s[i] <= 57) {
                v = (v * 10 + (int64_t)(s[i] - 48)) & 1048575;
                i++;
            }
            toks += v + 2;
        } else {
            i++;
            toks += 5;
        }
    }
    return toks;
}
int main(void) {
    const char *s = "fn compute_total(count: i64, scale_factor: i64) -> i64 {\n    var acc: i64 = 12345\n    var i: i64 = 0\n    while i < count { acc = (acc * 31 + i * 17) ^ scale_factor; i += 1 }\n    return acc + 98765\n}\n";
    size_t n = strlen(s);
    int64_t acc = 0;
    for (int64_t r = 0; r < 250000; r++) {
        const uint8_t *volatile p = (const uint8_t *)s;
        acc += tokenize(p, n);
    }
    return (int)(acc % 251);
}
