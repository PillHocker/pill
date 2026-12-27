/* experiments/exp_a_scaling/workloads/simd_dot.c: scaled i32 dot product (base: 2,000 x 16,384; plain loop for compiler auto-vec) */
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

__attribute__((noinline)) static int64_t dot(const int32_t *x, const int32_t *y, size_t n) {
    uint32_t s = 0;
    for (size_t i = 0; i < n; i++) {
        s += (uint32_t)x[i] * (uint32_t)y[i];
    }
    return (int32_t)s;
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
    size_t n = (size_t)((16384ULL * num) / den);
    int32_t *x = (int32_t *)malloc(n * sizeof(int32_t));
    int32_t *y = (int32_t *)malloc(n * sizeof(int32_t));
    if (!x || !y) return 42;
    for (size_t i = 0; i < n; i++) {
        x[i] = (int32_t)(((uint64_t)i * 3ULL + 1ULL + seed) & 31ULL);
        y[i] = (int32_t)(((uint64_t)i * 5ULL + 2ULL + seed) & 31ULL);
    }
    int64_t setup_ns = now_ns() - s0;

    uint64_t last_chk = 0;
    for (uint64_t w = 0; w < warmup; w++) {
        int64_t acc = 0;
        for (int r = 0; r < 2000; r++) {
            int32_t *volatile vx = x;
            acc += dot(vx, y, n);
        }
        __asm__ volatile("" : "+r"(acc) : : "memory");
        last_chk = (uint64_t)acc;
    }

    for (uint64_t it = 0; it < iters; it++) {
        int64_t t0 = now_ns();
        int64_t acc = 0;
        for (int r = 0; r < 2000; r++) {
            int32_t *volatile vx = x;
            acc += dot(vx, y, n);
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

    free(x);
    free(y);
    free(rec_ns);
    free(rec_chk);
    return 0;
}
