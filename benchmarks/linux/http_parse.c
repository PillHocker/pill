// benchmarks/linux/http_parse.c: parse one HTTP/1.1 request 500,000 times
#include <stdint.h>
#include <string.h>
static int64_t parse(const uint8_t*w,size_t n){size_t i=0;int64_t m=0,p=0,h=0,b=0;
while(i<n&&w[i]!=' '){m++;i++;} if(i<n)i++; while(i<n&&w[i]!=' '){p++;i++;} if(i<n)i++;
while(i+1<n&&!(w[i]=='\r'&&w[i+1]=='\n'))i++; i+=2;
while(i+1<n){if(w[i]=='\r'&&w[i+1]=='\n')break;h++;while(i+1<n&&!(w[i]=='\r'&&w[i+1]=='\n')){b++;i++;}i+=2;}
return m+p+h*17+b;}
int main(void){const char*s="GET /api/v1/items?limit=50&offset=100 HTTP/1.1\r\nHost: api.example.com\r\nUser-Agent: pill-bench/0.1\r\nAccept: application/json\r\nConnection: keep-alive\r\nX-Request-Id: 9f8e7d6c5b4a3210\r\n\r\n";
size_t n=strlen(s);int64_t acc=0;for(int k=0;k<500000;k++){const uint8_t*volatile q=(const uint8_t*)s;acc+=parse(q,n);}
return (int)(acc%251);}
