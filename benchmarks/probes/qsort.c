// benchmarks/probes/qsort.c: not used to tune the compiler; see README.md here
#include <stdint.h>
#include <stdlib.h>
static void qs(int64_t*a,int64_t lo,int64_t hi){if(lo>=hi)return;int64_t p=a[(lo+hi)>>1],i=lo,j=hi;while(i<=j){while(a[i]<p)i++;while(a[j]>p)j--;if(i<=j){int64_t t=a[i];a[i]=a[j];a[j]=t;i++;j--;}}qs(a,lo,j);qs(a,i,hi);}
int main(void){int64_t n=1000000,*a=malloc(n*8);uint64_t x=88172645463325252;for(int64_t i=0;i<n;i++){x=(x*6364136+1013904223)&1152921504606846975;a[i]=x;}qs(a,0,n-1);for(int64_t i=1;i<n;i++)if(a[i-1]>a[i])return 1;return (a[0]^a[n/2]^a[n-1])&127;}
