// benchmarks/probes/collatz.c: not used to tune the compiler; see README.md here
#include <stdint.h>
int main(void){int64_t best=0;for(int64_t n=1;n<300000;n++){int64_t x=n,s=0;while(x!=1){if((x&1)==0)x=x/2;else x=x*3+1;s++;}if(s>best)best=s;}return best%251;}
