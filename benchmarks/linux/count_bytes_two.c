// benchmarks/linux/count_bytes_two.c: count_bytes counting two byte values, '\n' and '\r'; same answer on this data
#include <stdint.h>
#include <stdlib.h>
__attribute__((noinline)) static int64_t count_nl(const uint8_t*b,size_t n){int64_t c=0;for(size_t i=0;i<n;i++)if(b[i]==10||b[i]==13)c++;return c;}
int main(void){size_t n=4*1024*1024;uint8_t*b=malloc(n);for(size_t i=0;i<n;i++)b[i]=(i%64==63)?'\n':'a';
int64_t t=0;for(int r=0;r<32;r++){uint8_t*volatile q=b;t+=count_nl(q,n);}return (int)(t%251);}
