// benchmarks/linux/fib_xor.c: fib(38) with one extra xor; checks that a fib win is not one matched code shape
#include <stdint.h>
static int64_t fib(int64_t n){ return n<2?n:(fib(n-1)^1)+fib(n-2); }
int main(void){ volatile int64_t n=38; return (int)(fib(n)%251); }
