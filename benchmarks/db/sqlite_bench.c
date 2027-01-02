// benchmarks/db/sqlite_bench.c — SQLite 3.46.1 (WAL mode) comparison harness via dlopen(libsqlite3.so.0)
// Usage: sqlite_bench <mode> <db_path> [extra]
// Modes:
//   write_seq_batched <path> <sync_mode>   (100K sequential puts, commit every 1000)
//   write_rnd_batched <path> <sync_mode>   (100K scrambled puts, commit every 1000)
//   write_dur_1k      <path> <sync_mode>   (1,000 per-op durable commits)
//   read_1m           <path> <cache_kb>    (1M random lookups over 100K keys)
//   scan_500k_prep    <path>               (populate 500K keys)
//   scan_500k_sum     <path>               (SELECT SUM(v) FROM kv)
//   scan_500k_cnt     <path>               (SELECT COUNT(*) FROM kv WHERE v > 1750000)
//   rec_prep          <path>               (10K committed WAL puts, autocheckpoint=0, no close checkpoint)
//   rec_open          <path>               (time opening + triggering recovery/read of key 9999)

#define _GNU_SOURCE
#include <dlfcn.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

typedef struct sqlite3 sqlite3;
typedef struct sqlite3_stmt sqlite3_stmt;

#define SQLITE_OK 0
#define SQLITE_ROW 100
#define SQLITE_DONE 101
#define SQLITE_OPEN_READWRITE 0x00000002
#define SQLITE_OPEN_CREATE 0x00000004

typedef int (*fn_open_v2)(const char *, sqlite3 **, int, const char *);
typedef int (*fn_close_v2)(sqlite3 *);
typedef int (*fn_exec)(sqlite3 *, const char *, int (*)(void *, int, char **, char **), void *, char **);
typedef int (*fn_prepare_v2)(sqlite3 *, const char *, int, sqlite3_stmt **, const char **);
typedef int (*fn_bind_int64)(sqlite3_stmt *, int, int64_t);
typedef int (*fn_step)(sqlite3_stmt *);
typedef int (*fn_reset)(sqlite3_stmt *);
typedef int (*fn_finalize)(sqlite3_stmt *);
typedef int64_t (*fn_col_int64)(sqlite3_stmt *, int);
typedef const char *(*fn_errmsg)(sqlite3 *);

static uint64_t now_ns(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + (uint64_t)ts.tv_nsec;
}

static fn_open_v2 p_open_v2;
static fn_close_v2 p_close_v2;
static fn_exec p_exec;
static fn_prepare_v2 p_prepare_v2;
static fn_bind_int64 p_bind_int64;
static fn_step p_step;
static fn_reset p_reset;
static fn_finalize p_finalize;
static fn_col_int64 p_col_int64;
static fn_errmsg p_errmsg;

static void exec_or_die(sqlite3 *db, const char *sql) {
    char *err = NULL;
    if (p_exec(db, sql, NULL, NULL, &err) != SQLITE_OK) {
        fprintf(stderr, "sqlite exec failed [%s]: %s\n", sql, err ? err : p_errmsg(db));
        exit(2);
    }
}

static void load_sqlite(void) {
    void *h = dlopen("libsqlite3.so.0", RTLD_LAZY);
    if (!h) {
        fprintf(stderr, "dlopen libsqlite3.so.0 failed: %s\n", dlerror());
        exit(1);
    }
    p_open_v2 = (fn_open_v2)dlsym(h, "sqlite3_open_v2");
    p_close_v2 = (fn_close_v2)dlsym(h, "sqlite3_close_v2");
    p_exec = (fn_exec)dlsym(h, "sqlite3_exec");
    p_prepare_v2 = (fn_prepare_v2)dlsym(h, "sqlite3_prepare_v2");
    p_bind_int64 = (fn_bind_int64)dlsym(h, "sqlite3_bind_int64");
    p_step = (fn_step)dlsym(h, "sqlite3_step");
    p_reset = (fn_reset)dlsym(h, "sqlite3_reset");
    p_finalize = (fn_finalize)dlsym(h, "sqlite3_finalize");
    p_col_int64 = (fn_col_int64)dlsym(h, "sqlite3_column_int64");
    p_errmsg = (fn_errmsg)dlsym(h, "sqlite3_errmsg");
}

int main(int argc, char **argv) {
    if (argc < 3) {
        fprintf(stderr, "usage: %s <mode> <db_path> [arg]\n", argv[0]);
        return 1;
    }
    const char *mode = argv[1];
    const char *path = argv[2];
    const char *extra = argc >= 4 ? argv[3] : "NORMAL";
    load_sqlite();

    sqlite3 *db = NULL;
    if (strcmp(mode, "rec_open") == 0) {
        uint64_t t0 = now_ns();
        if (p_open_v2(path, &db, SQLITE_OPEN_READWRITE, NULL) != SQLITE_OK) {
            fprintf(stderr, "open failed: %s\n", p_errmsg(db));
            return 2;
        }
        sqlite3_stmt *st = NULL;
        p_prepare_v2(db, "SELECT v FROM kv WHERE k = 9999", -1, &st, NULL);
        int64_t val = -1;
        if (p_step(st) == SQLITE_ROW) val = p_col_int64(st, 0);
        p_finalize(st);
        uint64_t t1 = now_ns();
        p_close_v2(db);
        printf("ns=%llu check=%lld\n", (unsigned long long)(t1 - t0), (long long)val);
        return val == 9999 * 3 + 5 ? 0 : 3;
    }

    if (p_open_v2(path, &db, SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE, NULL) != SQLITE_OK) {
        fprintf(stderr, "open failed\n");
        return 2;
    }
    exec_or_die(db, "PRAGMA journal_mode=WAL;");
    exec_or_die(db, "PRAGMA page_size=4096;");
    char pragma_sync[64];
    snprintf(pragma_sync, sizeof(pragma_sync), "PRAGMA synchronous=%s;",
             strcmp(mode, "read_1m") == 0 || strcmp(mode, "scan_500k_prep") == 0 || strcmp(mode, "scan_500k_sum") == 0 || strcmp(mode, "scan_500k_cnt") == 0 ? "NORMAL" : extra);
    exec_or_die(db, pragma_sync);

    if (strcmp(mode, "write_seq_batched") == 0 || strcmp(mode, "write_rnd_batched") == 0) {
        int rnd = strcmp(mode, "write_rnd_batched") == 0;
        exec_or_die(db, "DROP TABLE IF EXISTS kv;");
        exec_or_die(db, "CREATE TABLE kv (k INTEGER PRIMARY KEY, v INTEGER) WITHOUT ROWID;");
        sqlite3_stmt *st = NULL;
        p_prepare_v2(db, "INSERT OR REPLACE INTO kv(k, v) VALUES(?, ?)", -1, &st, NULL);
        uint64_t t0 = now_ns();
        exec_or_die(db, "BEGIN;");
        for (uint64_t i = 0; i < 100000; i++) {
            uint64_t key = rnd ? ((i * 7919ULL) % 100000ULL) : i;
            p_bind_int64(st, 1, (int64_t)key);
            p_bind_int64(st, 2, (int64_t)(key * 3 + 5));
            if (p_step(st) != SQLITE_DONE) return 3;
            p_reset(st);
            if ((i + 1) % 1000 == 0) {
                exec_or_die(db, "COMMIT;");
                if (i + 1 < 100000) exec_or_die(db, "BEGIN;");
            }
        }
        uint64_t t1 = now_ns();
        p_finalize(st);
        p_close_v2(db);
        printf("ns=%llu check=100000\n", (unsigned long long)(t1 - t0));
        return 0;
    }

    if (strcmp(mode, "write_dur_1k") == 0) {
        exec_or_die(db, "DROP TABLE IF EXISTS kv;");
        exec_or_die(db, "CREATE TABLE kv (k INTEGER PRIMARY KEY, v INTEGER) WITHOUT ROWID;");
        sqlite3_stmt *st = NULL;
        p_prepare_v2(db, "INSERT OR REPLACE INTO kv(k, v) VALUES(?, ?)", -1, &st, NULL);
        uint64_t t0 = now_ns();
        for (uint64_t i = 0; i < 1000; i++) {
            p_bind_int64(st, 1, (int64_t)i);
            p_bind_int64(st, 2, (int64_t)(i * 3 + 5));
            if (p_step(st) != SQLITE_DONE) return 3;
            p_reset(st);
        }
        uint64_t t1 = now_ns();
        p_finalize(st);
        p_close_v2(db);
        printf("ns=%llu check=1000\n", (unsigned long long)(t1 - t0));
        return 0;
    }

    if (strcmp(mode, "read_1m") == 0) {
        unsigned long long cache_kb = strtoull(extra, NULL, 10);
        char pbuf[64];
        snprintf(pbuf, sizeof(pbuf), "PRAGMA cache_size=-%s;", extra);
        exec_or_die(db, pbuf);
        if (cache_kb >= 4096) {
            sqlite3_stmt *wst = NULL;
            p_prepare_v2(db, "SELECT SUM(v) FROM kv", -1, &wst, NULL);
            if (p_step(wst) != SQLITE_ROW) return 3;
            p_finalize(wst);
        }
        sqlite3_stmt *st = NULL;
        p_prepare_v2(db, "SELECT v FROM kv WHERE k = ?", -1, &st, NULL);
        uint64_t x = 0x9E3779B97F4A7C15ULL;
        uint64_t sum = 0;
        uint64_t t0 = now_ns();
        for (uint64_t i = 0; i < 1000000; i++) {
            x = x * 6364136223846793005ULL + 1442695040888963407ULL;
            uint64_t key = (x >> 32) % 100000ULL;
            p_bind_int64(st, 1, (int64_t)key);
            if (p_step(st) == SQLITE_ROW) sum += (uint64_t)p_col_int64(st, 0);
            p_reset(st);
        }
        uint64_t t1 = now_ns();
        p_finalize(st);
        p_close_v2(db);
        printf("ns=%llu check=%llu\n", (unsigned long long)(t1 - t0), (unsigned long long)sum);
        return 0;
    }

    if (strcmp(mode, "scan_500k_prep") == 0) {
        exec_or_die(db, "DROP TABLE IF EXISTS kv;");
        exec_or_die(db, "CREATE TABLE kv (k INTEGER PRIMARY KEY, v INTEGER) WITHOUT ROWID;");
        sqlite3_stmt *st = NULL;
        p_prepare_v2(db, "INSERT INTO kv(k, v) VALUES(?, ?)", -1, &st, NULL);
        exec_or_die(db, "BEGIN;");
        for (uint64_t i = 0; i < 500000; i++) {
            p_bind_int64(st, 1, (int64_t)i);
            p_bind_int64(st, 2, (int64_t)(i * 7 + 3));
            if (p_step(st) != SQLITE_DONE) return 3;
            p_reset(st);
        }
        exec_or_die(db, "COMMIT;");
        p_finalize(st);
        p_close_v2(db);
        printf("ns=0 check=500000\n");
        return 0;
    }

    if (strcmp(mode, "scan_500k_sum") == 0 || strcmp(mode, "scan_500k_cnt") == 0) {
        exec_or_die(db, "PRAGMA cache_size=-32768;");
        const char *sql = strcmp(mode, "scan_500k_sum") == 0
            ? "SELECT SUM(v) FROM kv"
            : "SELECT COUNT(*) FROM kv WHERE v > 1750000";
        sqlite3_stmt *st = NULL;
        p_prepare_v2(db, sql, -1, &st, NULL);
        // Warm page cache before timing pure scan aggregation.
        if (p_step(st) != SQLITE_ROW) return 3;
        p_reset(st);
        uint64_t t0 = now_ns();
        uint64_t res = 0;
        if (p_step(st) == SQLITE_ROW) res = (uint64_t)p_col_int64(st, 0);
        uint64_t t1 = now_ns();
        p_finalize(st);
        p_close_v2(db);
        printf("ns=%llu check=%llu\n", (unsigned long long)(t1 - t0), (unsigned long long)res);
        return 0;
    }

    if (strcmp(mode, "rec_prep") == 0) {
        exec_or_die(db, "PRAGMA wal_autocheckpoint=0;");
        exec_or_die(db, "PRAGMA synchronous=FULL;");
        exec_or_die(db, "DROP TABLE IF EXISTS kv;");
        exec_or_die(db, "CREATE TABLE kv (k INTEGER PRIMARY KEY, v INTEGER) WITHOUT ROWID;");
        sqlite3_stmt *st = NULL;
        p_prepare_v2(db, "INSERT OR REPLACE INTO kv(k, v) VALUES(?, ?)", -1, &st, NULL);
        exec_or_die(db, "BEGIN;");
        for (uint64_t i = 0; i < 10000; i++) {
            p_bind_int64(st, 1, (int64_t)i);
            p_bind_int64(st, 2, (int64_t)(i * 3 + 5));
            if (p_step(st) != SQLITE_DONE) return 3;
            p_reset(st);
        }
        exec_or_die(db, "COMMIT;");
        p_finalize(st);
        // Simulate abrupt crash without closing/checkpointing DB file.
        _exit(0);
    }

    fprintf(stderr, "unknown mode: %s\n", mode);
    p_close_v2(db);
    return 1;
}
