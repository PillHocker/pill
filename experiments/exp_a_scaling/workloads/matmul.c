/* experiments/exp_a_scaling/workloads/matmul.c: scaled dense f64 matrix multiply (base: 128x128, scaled by element count) */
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

static uint64_t isqrt_u64(uint64_t x) {
    uint64_t r = 0;
    while ((r + 1ULL) * (r + 1ULL) <= x) r++;
    return r;
}

__attribute__((noinline)) static void matmul(
    const double *restrict a,
    const double *restrict b,
    double *restrict c,
    size_t n
) {
    for (size_t i = 0; i < n; i++) {
        for (size_t j = 0; j < n; j++) c[i * n + j] = 0.0;
        for (size_t k = 0; k < n; k++) {
            double aik = a[i * n + k];
            for (size_t j = 0; j < n; j++) {
                c[i * n + j] = c[i * n + j] + aik * b[k * n + j];
            }
        }
    }
}

static uint64_t sum_chk(const double *c, size_t total) {
    double sum = 0.0;
    for (size_t i = 0; i < total; i++) sum = sum + c[i];
    return (uint64_t)(int64_t)(sum * 64.0);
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
    uint64_t target_elems = (16384ULL * num) / den;
    uint64_t r_sqrt = isqrt_u64(target_elems);
    uint64_t n_u64 = ((r_sqrt + 2ULL) / 4ULL) * 4ULL;
    if (n_u64 < 4ULL) n_u64 = 4ULL;
    size_t n = (size_t)n_u64;
    size_t total = n * n;
    double *a = (double *)malloc(total * sizeof(double));
    double *b = (double *)malloc(total * sizeof(double));
    double *c = (double *)malloc(total * sizeof(double));
    if (!a || !b || !c) return 42;
    for (size_t i = 0; i < total; i++) {
        a[i] = (double)(((uint64_t)i * 7ULL + 3ULL + seed) & 31ULL) * 0.125;
        b[i] = (double)(((uint64_t)i * 11ULL + 5ULL + seed) & 31ULL) * 0.125;
    }
    int64_t setup_ns = now_ns() - s0;

    uint64_t last_chk = 0;
    for (uint64_t w = 0; w < warmup; w++) {
        for (int r = 0; r < 4; r++) {
            double *volatile va = a;
            matmul(va, b, c, n);
        }
        last_chk = sum_chk(c, total);
    }

    for (uint64_t it = 0; it < iters; it++) {
        int64_t t0 = now_ns();
        for (int r = 0; r < 4; r++) {
            double *volatile va = a;
            matmul(va, b, c, n);
        }
        int64_t dt = now_ns() - t0;
        uint64_t chk = sum_chk(c, total);
        rec_ns[it] = dt;
        rec_chk[it] = chk;
        last_chk = chk;
    }

    printf("SETUP_NS %lld\n", (long long)setup_ns);
    for (uint64_t it = 0; it < iters; it++) {
        printf("ITER %llu %lld %llu\n", (unsigned long long)it, (long long)rec_ns[it], (unsigned long long)rec_chk[it]);
    }
    printf("DONE %llu\n", (unsigned long long)last_chk);

    free(a);
    free(b);
    free(c);
    free(rec_ns);
    free(rec_chk);
    return 0;
}
