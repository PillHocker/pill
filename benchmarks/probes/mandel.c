// benchmarks/probes/mandel.c: not used to tune the compiler; see README.md here
#include <stdint.h>
static int64_t iters(double cr,double ci){double zr=0,zi=0;for(int64_t n=0;n<200;n++){double r2=zr*zr,i2=zi*zi;if(r2+i2>4.0)return n;zi=2.0*zr*zi+ci;zr=r2-i2+cr;}return 200;}
int main(void){int64_t t=0;for(int y=0;y<400;y++)for(int x=0;x<400;x++)t+=iters(x*0.0075-2.0,y*0.0075-1.5);return t%251;}
