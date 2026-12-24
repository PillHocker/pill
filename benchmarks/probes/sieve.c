// benchmarks/probes/sieve.c: not used to tune the compiler; see README.md here
#include <stdint.h>
#include <stdlib.h>
__attribute__((noinline)) static int64_t sieve(uint8_t*p,size_t n){for(size_t i=0;i<n;i++)p[i]=1;for(size_t k=2;k*k<n;k++)if(p[k])for(size_t j=k*k;j<n;j+=k)p[j]=0;int64_t c=0;for(size_t i=2;i<n;i++)c+=p[i];return c;}
int main(void){size_t n=4000000;uint8_t*p=malloc(n);int64_t t=0;for(int r=0;r<6;r++)t+=sieve(p,n);return t%251;}
