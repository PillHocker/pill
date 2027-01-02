// benchmarks/db/olap/olap_c_bench.c — 10,000,000-row AVX2 C baseline matching olap_bench.pill
// Compile: gcc -O3 -mavx2 -mbmi -Wall -Wextra -o /tmp/olap_c_bench benchmarks/db/olap/olap_c_bench.c

#include <immintrin.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <time.h>

#define TOTAL_ROWS 10000000
#define BATCH_SIZE 2048
#define NUM_BATCHES 4883

typedef struct __attribute__((aligned(32))) {
    uint64_t len;
    uint64_t groups[BATCH_SIZE];
    int64_t prices[BATCH_SIZE];
    int64_t amounts[BATCH_SIZE];
} Batch;

static uint64_t now_ns(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + (uint64_t)ts.tv_nsec;
}

static uint16_t filter_gt_i64_avx2(const int64_t *data, size_t n, int64_t thresh, uint16_t *out) {
    size_t i = 0, cnt = 0;
    __m256i vt = _mm256_set1_epi64x(thresh);
    for (; i + 4 <= n; i += 4) {
        __m256i v = _mm256_loadu_si256((const __m256i *)(data + i));
        __m256i cmp = _mm256_cmpgt_epi64(v, vt);
        unsigned m = (unsigned)_mm256_movemask_pd(_mm256_castsi256_pd(cmp));
        while (m) {
            unsigned lane = (unsigned)__builtin_ctz(m);
            out[cnt++] = (uint16_t)(i + lane);
            m &= m - 1;
        }
    }
    for (; i < n; i++) {
        if (data[i] > thresh) out[cnt++] = (uint16_t)i;
    }
    return (uint16_t)cnt;
}

int main(void) {
    Batch *batches = NULL;
    if (posix_memalign((void **)&batches, 32, (size_t)NUM_BATCHES * sizeof(Batch)) != 0 || !batches) return 1;

    uint64_t x = 0x123456789ABCDEF0ULL;
    size_t rem = TOTAL_ROWS;
    for (size_t bi = 0; bi < NUM_BATCHES; bi++) {
        size_t n = rem > BATCH_SIZE ? BATCH_SIZE : rem;
        batches[bi].len = n;
        for (size_t r = 0; r < n; r++) {
            x = x * 6364136223846793005ULL + 1442695040888963407ULL;
            batches[bi].groups[r] = (x >> 40) & 63ULL;
            batches[bi].prices[r] = (int64_t)((x >> 20) % 1000ULL);
            batches[bi].amounts[r] = (int64_t)((x >> 8) % 500ULL) - 100;
        }
        rem -= n;
    }

    const int64_t thresh = 750;
    uint16_t sel[BATCH_SIZE];

    uint64_t t0 = now_ns();
    uint64_t matched = 0;
    int64_t total_sum = 0;
    for (size_t bi = 0; bi < NUM_BATCHES; bi++) {
        uint16_t cnt = filter_gt_i64_avx2(batches[bi].prices, batches[bi].len, thresh, sel);
        matched += cnt;
        for (uint16_t j = 0; j < cnt; j++) {
            total_sum += batches[bi].amounts[sel[j]];
        }
    }
    uint64_t t1 = now_ns();

    int64_t gsum[64] = {0};
    uint64_t gcnt[64] = {0};
    uint64_t t2 = now_ns();
    for (size_t bi = 0; bi < NUM_BATCHES; bi++) {
        uint16_t cnt = filter_gt_i64_avx2(batches[bi].prices, batches[bi].len, thresh, sel);
        for (uint16_t j = 0; j < cnt; j++) {
            uint16_t row = sel[j];
            uint64_t g = batches[bi].groups[row];
            gsum[g] += batches[bi].amounts[row];
            gcnt[g]++;
        }
    }
    uint64_t t3 = now_ns();

    uint64_t g_xor = 0;
    for (uint64_t g = 0; g < 64; g++) {
        g_xor ^= ((uint64_t)gsum[g] * 131ULL + gcnt[g]);
    }
    printf("matched=%llu total_sum=%lld group_xor=%llu sum_ns=%llu gb_ns=%llu\n",
           (unsigned long long)matched, (long long)total_sum, (unsigned long long)g_xor,
           (unsigned long long)(t1 - t0), (unsigned long long)(t3 - t2));
    free(batches);
    return 0;
}
