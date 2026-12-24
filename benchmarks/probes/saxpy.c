// benchmarks/probes/saxpy.c: not used to tune the compiler; see README.md here
#include <stdint.h>
#include <stdlib.h>
__attribute__((noinline)) static void saxpy(const double*restrict x,double*restrict y,size_t n,double k){for(size_t i=0;i<n;i++)y[i]=y[i]+x[i]*k;}
int main(void){size_t n=16384;double*x=malloc(n*8),*y=malloc(n*8);for(size_t i=0;i<n;i++){x[i]=i&7;y[i]=1;}for(int r=0;r<3000;r++)saxpy(x,y,n,0.5);return (int64_t)y[5]%251;}
