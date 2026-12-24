// benchmarks/linux/simd_dot.c: 2,000 dot products of 16,384 i32 (Pill uses AVX2 intrinsics, the others plain loops)
#include <stdint.h>
#include <stdlib.h>
__attribute__((noinline)) static int64_t dot(const int32_t*x,const int32_t*y,size_t n){uint32_t s=0;for(size_t i=0;i<n;i++)s+=(uint32_t)x[i]*(uint32_t)y[i];return (int32_t)s;}
int main(void){size_t n=16384;int32_t*x=malloc(n*4),*y=malloc(n*4);
for(size_t i=0;i<n;i++){x[i]=(i*3+1)&31;y[i]=(i*5+2)&31;}
int64_t acc=0;for(int r=0;r<2000;r++){int32_t*volatile vx=x;acc+=dot(vx,y,n);}
return (int)(acc%251);}
