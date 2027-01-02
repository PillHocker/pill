// benchmarks/db/oltp/sqlite_mt_bench.c — Multi-thread SQLite 3.46.1 WAL comparison harness
// Compile: gcc -O3 -Wall -Wextra -o /tmp/sqlite_mt_bench benchmarks/db/oltp/sqlite_mt_bench.c -ldl -lpthread
// Usage: sqlite_mt_bench <db_path> <read|mixed> <threads> <ops_per_thread>

#define _GNU_SOURCE
#include <dlfcn.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

typedef struct sqlite3 sqlite3;
typedef struct sqlite3_stmt sqlite3_stmt;

#define SQLITE_OK 0
#define SQLITE_BUSY 5
#define SQLITE_ROW 100
#define SQLITE_DONE 101
#define SQLITE_OPEN_READWRITE 0x00000002
#define SQLITE_OPEN_CREATE 0x00000004
#define SQLITE_OPEN_FULLMUTEX 0x00010000

typedef int (*fn_open_v2)(const char *, sqlite3 **, int, const char *);
typedef int (*fn_close_v2)(sqlite3 *);
typedef int (*fn_exec)(sqlite3 *, const char *, int (*)(void *, int, char **, char **), void *, char **);
typedef int (*fn_busy_timeout)(sqlite3 *, int);
typedef int (*fn_prepare_v2)(sqlite3 *, const char *, int, sqlite3_stmt **, const char **);
typedef int (*fn_bind_int64)(sqlite3_stmt *, int, int64_t);
typedef int (*fn_step)(sqlite3_stmt *);
typedef int (*fn_reset)(sqlite3_stmt *);
typedef int (*fn_finalize)(sqlite3_stmt *);
typedef int64_t (*fn_col_int64)(sqlite3_stmt *, int);
typedef const char *(*fn_errmsg)(sqlite3 *);

static fn_open_v2 p_open_v2;
static fn_close_v2 p_close_v2;
static fn_exec p_exec;
static fn_busy_timeout p_busy_timeout;
static fn_prepare_v2 p_prepare_v2;
static fn_bind_int64 p_bind_int64;
static fn_step p_step;
static fn_reset p_reset;
static fn_finalize p_finalize;
static fn_col_int64 p_col_int64;
static fn_errmsg p_errmsg;

static uint64_t now_ns(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + (uint64_t)ts.tv_nsec;
}

static void load_sqlite(void) {
    void *h = dlopen("libsqlite3.so.0", RTLD_LAZY);
    if (!h) { fprintf(stderr, "dlopen failed: %s\n", dlerror()); exit(1); }
    p_open_v2 = (fn_open_v2)dlsym(h, "sqlite3_open_v2");
    p_close_v2 = (fn_close_v2)dlsym(h, "sqlite3_close_v2");
    p_exec = (fn_exec)dlsym(h, "sqlite3_exec");
    p_busy_timeout = (fn_busy_timeout)dlsym(h, "sqlite3_busy_timeout");
    p_prepare_v2 = (fn_prepare_v2)dlsym(h, "sqlite3_prepare_v2");
    p_bind_int64 = (fn_bind_int64)dlsym(h, "sqlite3_bind_int64");
    p_step = (fn_step)dlsym(h, "sqlite3_step");
    p_reset = (fn_reset)dlsym(h, "sqlite3_reset");
    p_finalize = (fn_finalize)dlsym(h, "sqlite3_finalize");
    p_col_int64 = (fn_col_int64)dlsym(h, "sqlite3_column_int64");
    p_errmsg = (fn_errmsg)dlsym(h, "sqlite3_errmsg");
}

static void exec_or_die(sqlite3 *db, const char *sql) {
    char *err = NULL;
    if (p_exec(db, sql, NULL, NULL, &err) != SQLITE_OK) {
        fprintf(stderr, "sqlite exec [%s] failed: %s\n", sql, err ? err : p_errmsg(db));
        exit(2);
    }
}

static int cmp_u64(const void *a, const void *b) {
    uint64_t x = *(const uint64_t *)a, y = *(const uint64_t *)b;
    return (x > y) - (x < y);
}

#define MAX_SAMPLES_PER_T 4096
#define NUM_KEYS 100000ULL

typedef struct {
    const char *path;
    int mixed;
    int tid;
    uint64_t ops;
    pthread_barrier_t *bar;
    uint64_t samples[MAX_SAMPLES_PER_T];
    size_t scount;
    int64_t errors;
} WorkerArg;

static void *worker_fn(void *arg) {
    WorkerArg *w = (WorkerArg *)arg;
    sqlite3 *db = NULL;
    if (p_open_v2(w->path, &db, SQLITE_OPEN_READWRITE | SQLITE_OPEN_FULLMUTEX, NULL) != SQLITE_OK) {
        w->errors = (int64_t)w->ops;
        pthread_barrier_wait(w->bar);
        return NULL;
    }
    p_busy_timeout(db, 5000);
    exec_or_die(db, "PRAGMA synchronous=NORMAL;");
    exec_or_die(db, "PRAGMA cache_size=-16384;");

    sqlite3_stmt *wst = NULL;
    p_prepare_v2(db, "SELECT SUM(v) FROM kv", -1, &wst, NULL);
    p_step(wst);
    p_finalize(wst);

    sqlite3_stmt *sel = NULL, *ins = NULL;
    p_prepare_v2(db, "SELECT v FROM kv WHERE k = ?", -1, &sel, NULL);
    p_prepare_v2(db, "INSERT OR REPLACE INTO kv(k, v) VALUES(?, ?)", -1, &ins, NULL);

    uint64_t x = 0x9E3779B97F4A7C15ULL ^ ((uint64_t)(w->tid + 1) * 0xBF58476D1CE4E5B9ULL);
    size_t sc = 0;
    int64_t errs = 0;
    pthread_barrier_wait(w->bar);

    for (uint64_t i = 0; i < w->ops; i++) {
        x = x * 6364136223846793005ULL + 1442695040888963407ULL;
        uint64_t key = (x >> 32) % NUM_KEYS;
        int do_s = ((i & 63) == 0) && (sc < MAX_SAMPLES_PER_T);
        uint64_t op_t0 = do_s ? now_ns() : 0;
        if (w->mixed && (((x >> 16) % 10) == 0)) {
            uint64_t tag = 2 + (i & 0xFFFFULL);
            uint64_t val = (key << 32) | tag;
            p_bind_int64(ins, 1, (int64_t)key);
            p_bind_int64(ins, 2, (int64_t)val);
            int rc = p_step(ins);
            if (rc != SQLITE_DONE) errs++;
            p_reset(ins);
        } else {
            p_bind_int64(sel, 1, (int64_t)key);
            int rc = p_step(sel);
            if (rc != SQLITE_ROW) {
                errs++;
            } else {
                uint64_t v = (uint64_t)p_col_int64(sel, 0);
                if ((v >> 32) != key || (v & 0xFFFFFFFFULL) == 0) errs++;
            }
            p_reset(sel);
        }
        if (do_s) w->samples[sc++] = now_ns() - op_t0;
    }

    w->scount = sc;
    w->errors = errs;
    p_finalize(sel);
    p_finalize(ins);
    p_close_v2(db);
    return NULL;
}

int main(int argc, char **argv) {
    if (argc < 5) {
        fprintf(stderr, "usage: %s <db_path> <read|mixed> <threads> <ops_per_thread>\n", argv[0]);
        return 1;
    }
    load_sqlite();
    const char *path = argv[1];
    int mixed = strcmp(argv[2], "mixed") == 0;
    int nt = atoi(argv[3]);
    if (nt < 1) nt = 1;
    if (nt > 16) nt = 16;
    uint64_t ops = strtoull(argv[4], NULL, 10);

    sqlite3 *db = NULL;
    if (p_open_v2(path, &db, SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE, NULL) != SQLITE_OK) return 2;
    exec_or_die(db, "PRAGMA journal_mode=WAL;");
    exec_or_die(db, "PRAGMA page_size=4096;");
    exec_or_die(db, "PRAGMA synchronous=NORMAL;");
    exec_or_die(db, "DROP TABLE IF EXISTS kv;");
    exec_or_die(db, "CREATE TABLE kv (k INTEGER PRIMARY KEY, v INTEGER) WITHOUT ROWID;");
    sqlite3_stmt *st = NULL;
    p_prepare_v2(db, "INSERT INTO kv(k, v) VALUES(?, ?)", -1, &st, NULL);
    exec_or_die(db, "BEGIN;");
    for (uint64_t k = 0; k < NUM_KEYS; k++) {
        p_bind_int64(st, 1, (int64_t)k);
        p_bind_int64(st, 2, (int64_t)((k << 32) | 1ULL));
        if (p_step(st) != SQLITE_DONE) return 3;
        p_reset(st);
    }
    exec_or_die(db, "COMMIT;");
    p_finalize(st);
    p_close_v2(db);

    pthread_t th[16];
    WorkerArg args[16];
    pthread_barrier_t bar;
    pthread_barrier_init(&bar, NULL, (unsigned)(nt + 1));

    for (int i = 0; i < nt; i++) {
        memset(&args[i], 0, sizeof(args[i]));
        args[i].path = path;
        args[i].mixed = mixed;
        args[i].tid = i;
        args[i].ops = ops;
        args[i].bar = &bar;
        pthread_create(&th[i], NULL, worker_fn, &args[i]);
    }
    pthread_barrier_wait(&bar);
    uint64_t t0 = now_ns();
    for (int i = 0; i < nt; i++) pthread_join(th[i], NULL);
    uint64_t t1 = now_ns();
    pthread_barrier_destroy(&bar);

    uint64_t elapsed = t1 - t0;
    int64_t tot_err = 0;
    size_t tot_s = 0;
    for (int i = 0; i < nt; i++) { tot_err += args[i].errors; tot_s += args[i].scount; }
    uint64_t *all = (uint64_t *)calloc(tot_s + 1, sizeof(uint64_t));
    size_t off = 0;
    for (int i = 0; i < nt; i++) {
        memcpy(all + off, args[i].samples, args[i].scount * sizeof(uint64_t));
        off += args[i].scount;
    }
    qsort(all, tot_s, sizeof(uint64_t), cmp_u64);
    uint64_t p99 = tot_s > 0 ? all[(tot_s * 99) / 100] : 0;
    uint64_t total_ops = (uint64_t)nt * ops;
    uint64_t ops_s = elapsed > 0 ? (total_ops * 1000000000ULL) / elapsed : 0;
    printf("ops=%llu ns=%llu ops_per_s=%llu p99_ns=%llu errors=%lld\n",
           (unsigned long long)total_ops, (unsigned long long)elapsed,
           (unsigned long long)ops_s, (unsigned long long)p99, (long long)tot_err);
    free(all);
    return tot_err == 0 ? 0 : 4;
}
