// benchmarks/linux/arena_graph.c: 10,240,000 hops through a 16,384-node graph
#include <stdint.h>
#include <stdlib.h>
typedef struct{int64_t val;uint64_t next,alt;int64_t gen;}Node;
int main(void){ enum{N=16384}; const uint64_t M=N-1; Node*volatile vp=malloc(N*sizeof(Node)); Node*p=vp;
for(uint64_t i=0;i<N;i++){p[i]=(Node){(int64_t)(i&255),(i*1103515245u+12345)&M,(i*214013+2531011)&M,(int64_t)i};}
p=vp; int64_t acc=0;
for(uint64_t r=0;r<20;r++)for(uint64_t s=0;s<2000;s++){uint64_t c=(s*37+r)&M;for(int h=0;h<256;h++){int64_t v=p[c].val;acc+=v;c=(v&1)?p[c].alt:p[c].next;}}
return (int)(acc%251);}
