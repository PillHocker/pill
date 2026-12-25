// benchmarks/probes/structs.c: not used to tune the compiler; see README.md here
#include <stdint.h>
typedef struct{uint64_t x,y,z;}V3;
static V3 add(V3 a,V3 b){return (V3){a.x+b.x,a.y+b.y,a.z+b.z};}
static V3 cross(V3 a,V3 b){return (V3){a.y*b.z-a.z*b.y,a.z*b.x-a.x*b.z,a.x*b.y-a.y*b.x};}
int main(void){V3 p={1,2,3},q={3,2,2};for(int i=0;i<10000000;i++)p=add(cross(p,q),q);return (p.x^(p.y*3)^(p.z*5))&127;}
