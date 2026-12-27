/* experiments/exp_a_scaling/workloads/nbody.c: scaled softened N-body integration (base: 32 bodies, 2,500 steps) */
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

static void init_bodies(double *px, double *py, double *vx, double *vy, size_t n, uint64_t seed) {
    for (size_t i = 0; i < n; i++) {
        px[i] = (double)i * 0.5 - 4.0;
        py[i] = (double)(((uint64_t)i * 5ULL + seed) & 15ULL) * 0.25 - 2.0;
        vx[i] = 0.0;
        vy[i] = 0.0;
    }
}

__attribute__((noinline)) static void step(
    double *restrict px,
    double *restrict py,
    double *restrict vx,
    double *restrict vy,
    size_t n,
    double dt
) {
    for (size_t i = 0; i < n; i++) {
        double xi = px[i], yi = py[i], fx = 0.0, fy = 0.0;
        for (size_t j = 0; j < n; j++) {
            if (j != i) {
                double dx = px[j] - xi;
                double dy = py[j] - yi;
                double d2 = dx * dx + dy * dy + 0.01;
                double inv = 1.0 / (d2 * d2);
                fx = fx + dx * inv;
                fy = fy + dy * inv;
            }
        }
        vx[i] = vx[i] + fx * dt;
        vy[i] = vy[i] + fy * dt;
    }
    for (size_t i = 0; i < n; i++) {
        px[i] = px[i] + vx[i] * dt;
        py[i] = py[i] + vy[i] * dt;
    }
}

static uint64_t energy_chk(const double *px, const double *py, size_t n) {
    double e = 0.0;
    for (size_t i = 0; i < n; i++) {
        e = e + px[i] * px[i] + py[i] * py[i];
    }
    return (uint64_t)(int64_t)(e * 100.0);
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
    size_t n = (size_t)((32ULL * num) / den);
    double *px = (double *)malloc(n * sizeof(double));
    double *py = (double *)malloc(n * sizeof(double));
    double *vx = (double *)malloc(n * sizeof(double));
    double *vy = (double *)malloc(n * sizeof(double));
    if (!px || !py || !vx || !vy) return 42;
    init_bodies(px, py, vx, vy, n, seed);
    int64_t setup_ns = now_ns() - s0;

    uint64_t last_chk = 0;
    for (uint64_t w = 0; w < warmup; w++) {
        init_bodies(px, py, vx, vy, n, seed);
        for (int s = 0; s < 2500; s++) {
            double *volatile vpx = px;
            step(vpx, py, vx, vy, n, 0.001);
        }
        last_chk = energy_chk(px, py, n);
    }

    for (uint64_t it = 0; it < iters; it++) {
        init_bodies(px, py, vx, vy, n, seed);
        int64_t t0 = now_ns();
        for (int s = 0; s < 2500; s++) {
            double *volatile vpx = px;
            step(vpx, py, vx, vy, n, 0.001);
        }
        int64_t dt = now_ns() - t0;
        uint64_t chk = energy_chk(px, py, n);
        rec_ns[it] = dt;
        rec_chk[it] = chk;
        last_chk = chk;
    }

    printf("SETUP_NS %lld\n", (long long)setup_ns);
    for (uint64_t it = 0; it < iters; it++) {
        printf("ITER %llu %lld %llu\n", (unsigned long long)it, (long long)rec_ns[it], (unsigned long long)rec_chk[it]);
    }
    printf("DONE %llu\n", (unsigned long long)last_chk);

    free(px);
    free(py);
    free(vx);
    free(vy);
    free(rec_ns);
    free(rec_chk);
    return 0;
}
