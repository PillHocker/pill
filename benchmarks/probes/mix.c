// benchmarks/probes/mix.c: not used to tune the compiler; see README.md here
#include <stdint.h>
static uint64_t rotl(uint64_t x,int k){return x<<k|x>>(64-k);}
int main(void){uint64_t a=1,b=2,c=3,d=4;for(int i=0;i<20000000;i++){a+=b;d=rotl(d^a,32);c+=d;b=rotl(b^c,24);a+=b;d=rotl(d^a,16);c+=d;b=rotl(b^c,63);}return (a^b^c^d)&127;}
