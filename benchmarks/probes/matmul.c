// benchmarks/probes/matmul.c
#include <stdint.h>
#include <stdlib.h>
__attribute__((noinline)) static void matmul(const double *restrict a, const double *restrict b, double *restrict c, size_t n) {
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
int main(void) {
    size_t n = 128;
    double *a = malloc(n * n * sizeof(double));
    double *b = malloc(n * n * sizeof(double));
    double *c = malloc(n * n * sizeof(double));
    for (size_t i = 0; i < n * n; i++) {
        a[i] = (double)((i * 7 + 3) & 31) * 0.125;
        b[i] = (double)((i * 11 + 5) & 31) * 0.125;
    }
    for (int r = 0; r < 4; r++) matmul(a, b, c, n);
    double sum = 0.0;
    for (size_t i = 0; i < n * n; i++) sum = sum + c[i];
    return (int)((int64_t)sum % 251);
}
