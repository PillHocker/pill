// benchmarks/probes/nbody.c
#include <stdint.h>
#include <stdlib.h>
__attribute__((noinline)) static void step(double *restrict px, double *restrict py, double *restrict vx, double *restrict vy, size_t n, double dt) {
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
int main(void) {
    size_t n = 32;
    double *px = malloc(n * 8), *py = malloc(n * 8), *vx = malloc(n * 8), *vy = malloc(n * 8);
    for (size_t i = 0; i < n; i++) {
        px[i] = (double)i * 0.5 - 4.0;
        py[i] = (double)((i * 5) & 15) * 0.25 - 2.0;
        vx[i] = 0.0;
        vy[i] = 0.0;
    }
    for (int s = 0; s < 2500; s++) step(px, py, vx, vy, n, 0.001);
    double e = 0.0;
    for (size_t i = 0; i < n; i++) e = e + px[i] * px[i] + py[i] * py[i];
    return (int)((int64_t)(e * 100.0) % 251);
}
