// benchmarks/linux/mat_loop.c: 200 x 256 x 256 integer multiply-accumulate
#include <stdint.h>
int main(void){ volatile int64_t vr=200,vi=256,vj=256; int64_t R=vr,I=vi,J=vj,acc=0;
for(int64_t r=0;r<R;r++)for(int64_t i=0;i<I;i++)for(int64_t j=0;j<J;j++){int64_t a=(i*3+r)&127,b=(j*5+r)&127;acc+=a*b+(a^b);}
return (int)(acc%251);}
