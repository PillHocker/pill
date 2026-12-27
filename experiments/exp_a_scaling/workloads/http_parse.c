/* experiments/exp_a_scaling/workloads/http_parse.c: scaled HTTP/1.1 request parser (base: 500,000 requests) */
#define _POSIX_C_SOURCE 200809L
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

static int64_t now_ns(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (int64_t)ts.tv_sec * 1000000000LL + (int64_t)ts.tv_nsec;
}

__attribute__((noinline)) static int64_t parse_http(const uint8_t *w, size_t n) {
    size_t i = 0;
    int64_t m = 0, p = 0, h = 0, b = 0;
    while (i < n && w[i] != ' ') { m++; i++; }
    if (i < n) i++;
    while (i < n && w[i] != ' ') { p++; i++; }
    if (i < n) i++;
    while (i + 1 < n && !(w[i] == '\r' && w[i + 1] == '\n')) i++;
    i += 2;
    while (i + 1 < n) {
        if (w[i] == '\r' && w[i + 1] == '\n') break;
        h++;
        while (i + 1 < n && !(w[i] == '\r' && w[i + 1] == '\n')) { b++; i++; }
        i += 2;
    }
    return m + p + h * 17 + b;
}

int main(int argc, char **argv) {
    uint64_t num = (argc > 1) ? strtoull(argv[1], NULL, 10) : 1ULL;
    uint64_t den = (argc > 2) ? strtoull(argv[2], NULL, 10) : 1ULL;
    uint64_t warmup = (argc > 3) ? strtoull(argv[3], NULL, 10) : 0ULL;
    uint64_t iters = (argc > 4) ? strtoull(argv[4], NULL, 10) : 1ULL;
    uint64_t seed = (argc > 5) ? strtoull(argv[5], NULL, 10) : 0ULL;
    if (den == 0) return 2;

    uint64_t rec_n = iters ? iters : 1ULL;
    int64_t *rec_ns = (int64_t *)malloc((size_t)(rec_n * sizeof(int64_t)));
    uint64_t *rec_chk = (uint64_t *)malloc((size_t)(rec_n * sizeof(uint64_t)));
    if (!rec_ns || !rec_chk) return 42;

    int64_t s0 = now_ns();
    const char *lit = "GET /api/v1/items?limit=50&offset=100 HTTP/1.1\r\nHost: api.example.com\r\nUser-Agent: pill-bench/0.1\r\nAccept: application/json\r\nConnection: keep-alive\r\nX-Request-Id: 9f8e7d6c5b4a3210\r\n\r\n";
    size_t n = strlen(lit);
    uint8_t *buf = (uint8_t *)malloc(n);
    if (!buf) return 42;
    memcpy(buf, lit, n);
    if (seed != 0) buf[n - 5] = (uint8_t)('0' + (seed % 10ULL));
    int64_t n_reqs = (int64_t)((500000ULL * num) / den);
    int64_t setup_ns = now_ns() - s0;

    uint64_t last_chk = 0;
    for (uint64_t w = 0; w < warmup; w++) {
        int64_t acc = 0;
        for (int64_t k = 0; k < n_reqs; k++) {
            const uint8_t *volatile q = buf;
            acc += parse_http(q, n);
        }
        __asm__ volatile("" : "+r"(acc) : : "memory");
        last_chk = (uint64_t)acc;
    }

    for (uint64_t it = 0; it < iters; it++) {
        int64_t t0 = now_ns();
        int64_t acc = 0;
        for (int64_t k = 0; k < n_reqs; k++) {
            const uint8_t *volatile q = buf;
            acc += parse_http(q, n);
        }
        __asm__ volatile("" : "+r"(acc) : : "memory");
        int64_t dt = now_ns() - t0;
        rec_ns[it] = dt;
        rec_chk[it] = (uint64_t)acc;
        last_chk = (uint64_t)acc;
    }

    printf("SETUP_NS %lld\n", (long long)setup_ns);
    for (uint64_t it = 0; it < iters; it++) {
        printf("ITER %llu %lld %llu\n", (unsigned long long)it, (long long)rec_ns[it], (unsigned long long)rec_chk[it]);
    }
    printf("DONE %llu\n", (unsigned long long)last_chk);

    free(buf);
    free(rec_ns);
    free(rec_chk);
    return 0;
}
