// benchmarks/probes/nqueens.c: not used to tune the compiler; see README.md here
#include <stdint.h>
static int64_t solve(int64_t all,int64_t cols,int64_t d1,int64_t d2){if(cols==all)return 1;int64_t f=all&~(cols|d1|d2),c=0;while(f){int64_t b=f&-f;f^=b;c+=solve(all,cols|b,(d1|b)<<1,(d2|b)>>1);}return c;}
int main(void){return solve(4095,0,0,0)%251;}
