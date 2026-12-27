/* experiments/exp_a_scaling/workloads/arena_graph.c: scaled pointer-chasing graph walk (base: 16,384 nodes, 10.24M hops) */
#define _POSIX_C_SOURCE 200809L
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <time.h>

typedef struct {
    int64_t val;
    uint64_t next;
    uint64_t alt;
    int64_t gen;
} Node;

static int64_t now_ns(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (int64_t)ts.tv_sec * 1000000000LL + (int64_t)ts.tv_nsec;
}

__attribute__((noinline)) static int64_t walk_graph(const Node *nodes, size_t n, size_t starts) {
    int64_t acc = 0;
    for (size_t r = 0; r < 20; r++) {
        for (size_t s = 0; s < starts; s++) {
            size_t cur = (s * 37 + r) % n;
            for (int h = 0; h < 256; h++) {
                int64_t v = nodes[cur].val;
                acc += v;
                cur = (v & 1) ? (size_t)nodes[cur].alt : (size_t)nodes[cur].next;
            }
        }
    }
    return acc;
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
    uint64_t n_u64 = (16384ULL * num) / den;
    size_t n = (size_t)n_u64;
    size_t starts = (size_t)((2000ULL * num) / den);
    Node *nodes = (Node *)malloc(n * sizeof(Node));
    if (!nodes) return 42;
    for (size_t i = 0; i < n; i++) {
        uint64_t iu = (uint64_t)i;
        nodes[i].val = (int64_t)(i & 255);
        nodes[i].next = (iu * 1103515245ULL + 12345ULL + seed) % n_u64;
        nodes[i].alt = (iu * 214013ULL + 2531011ULL + seed) % n_u64;
        nodes[i].gen = (int64_t)i;
    }
    int64_t setup_ns = now_ns() - s0;

    uint64_t last_chk = 0;
    for (uint64_t w = 0; w < warmup; w++) {
        Node *volatile vp = nodes;
        int64_t acc = walk_graph(vp, n, starts);
        __asm__ volatile("" : "+r"(acc) : : "memory");
        last_chk = (uint64_t)acc;
    }

    for (uint64_t it = 0; it < iters; it++) {
        int64_t t0 = now_ns();
        Node *volatile vp = nodes;
        int64_t acc = walk_graph(vp, n, starts);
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

    free(nodes);
    free(rec_ns);
    free(rec_chk);
    return 0;
}
