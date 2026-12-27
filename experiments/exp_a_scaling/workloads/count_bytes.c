/* experiments/exp_a_scaling/workloads/count_bytes.c: scaled newline counting (base: 4 MiB x 32 passes) */
#define _POSIX_C_SOURCE 200809L
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <time.h>

static int64_t now_ns(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (int64_t)ts.tv_sec * 1000000000LL + (int64_t)ts.tv_nsec;
}

__attribute__((noinline)) static int64_t count_nl(const uint8_t *b, size_t n) {
    int64_t c = 0;
    for (size_t i = 0; i < n; i++) {
        if (b[i] == '\n') c++;
    }
    return c;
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
    size_t n = (size_t)((4194304ULL * num) / den);
    uint8_t *buf = (uint8_t *)malloc(n);
    if (!buf) return 42;
    for (size_t i = 0; i < n; i++) {
        buf[i] = (((uint64_t)i + seed) % 64ULL == 63ULL) ? (uint8_t)'\n' : (uint8_t)'a';
    }
    int64_t setup_ns = now_ns() - s0;

    uint64_t last_chk = 0;
    for (uint64_t w = 0; w < warmup; w++) {
        int64_t total = 0;
        for (int r = 0; r < 32; r++) {
            uint8_t *volatile q = buf;
            total += count_nl(q, n);
        }
        __asm__ volatile("" : "+r"(total) : : "memory");
        last_chk = (uint64_t)total;
    }

    for (uint64_t it = 0; it < iters; it++) {
        int64_t t0 = now_ns();
        int64_t total = 0;
        for (int r = 0; r < 32; r++) {
            uint8_t *volatile q = buf;
            total += count_nl(q, n);
        }
        __asm__ volatile("" : "+r"(total) : : "memory");
        int64_t dt = now_ns() - t0;
        rec_ns[it] = dt;
        rec_chk[it] = (uint64_t)total;
        last_chk = (uint64_t)total;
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
