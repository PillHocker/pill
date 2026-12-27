/* experiments/exp_a_scaling/workloads/qsort.c: scaled Hoare quicksort on i64 (base: 1,000,000 elems) */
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

static void init_array(int64_t *a, int64_t n, uint64_t seed) {
    uint64_t x = 88172645463325252ULL + seed;
    for (int64_t i = 0; i < n; i++) {
        x = (x * 6364136ULL + 1013904223ULL) & 1152921504606846975ULL;
        a[i] = (int64_t)x;
    }
}

__attribute__((noinline)) static void qs(int64_t *a, int64_t lo, int64_t hi) {
    if (lo >= hi) return;
    int64_t p = a[(lo + hi) >> 1];
    int64_t i = lo, j = hi;
    while (i <= j) {
        while (a[i] < p) i++;
        while (a[j] > p) j--;
        if (i <= j) {
            int64_t t = a[i];
            a[i] = a[j];
            a[j] = t;
            i++;
            j--;
        }
    }
    qs(a, lo, j);
    qs(a, i, hi);
}

static uint64_t verify_and_chk(const int64_t *a, int64_t n) {
    for (int64_t i = 1; i < n; i++) {
        if (a[i - 1] > a[i]) exit(99);
    }
    return (uint64_t)a[0]
        ^ ((uint64_t)a[n / 4] << 1)
        ^ ((uint64_t)a[n / 2] << 2)
        ^ ((uint64_t)a[(3 * n) / 4] << 3)
        ^ (uint64_t)a[n - 1];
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
    int64_t n = (int64_t)((1000000ULL * num) / den);
    int64_t *a = (int64_t *)malloc((size_t)n * sizeof(int64_t));
    if (!a) return 42;
    init_array(a, n, seed);
    int64_t setup_ns = now_ns() - s0;

    uint64_t last_chk = 0;
    for (uint64_t w = 0; w < warmup; w++) {
        init_array(a, n, seed);
        int64_t *volatile va = a;
        qs(va, 0, n - 1);
        last_chk = verify_and_chk(va, n);
    }

    for (uint64_t it = 0; it < iters; it++) {
        init_array(a, n, seed);
        int64_t *volatile va = a;
        int64_t t0 = now_ns();
        qs(va, 0, n - 1);
        int64_t dt = now_ns() - t0;
        uint64_t chk = verify_and_chk(va, n);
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
    free(rec_ns);
    free(rec_chk);
    return 0;
}
