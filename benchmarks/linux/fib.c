// benchmarks/linux/fib.c: naive recursive fib(38)
#include <stdint.h>
static int64_t fib(int64_t n){ return n<2?n:fib(n-1)+fib(n-2); }
int main(void){ volatile int64_t n=38; return (int)(fib(n)%251); }
