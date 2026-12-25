// benchmarks/probes/bintree.c
#include <stdint.h>
#include <stdlib.h>
typedef struct { int64_t key; int32_t left; int32_t right; } TreeNode;
static int64_t tree_sum(const TreeNode *nodes, int32_t idx, int64_t depth) {
    if (idx < 0) return 0;
    TreeNode nd = nodes[idx];
    return nd.key * depth + tree_sum(nodes, nd.left, depth + 1) + tree_sum(nodes, nd.right, depth + 1);
}
int main(void) {
    size_t n = 120000;
    TreeNode *nodes = malloc(n * sizeof(TreeNode));
    uint64_t x = 12345678901234567ULL;
    nodes[0] = (TreeNode){500000, -1, -1};
    for (int32_t count = 1; (size_t)count < n; count++) {
        x = x * 6364136223846793005ULL + 1442695040888963407ULL;
        int64_t key = (int64_t)((x >> 20) & 1048575ULL);
        nodes[count] = (TreeNode){key, -1, -1};
        int32_t cur = 0;
        for (;;) {
            if (key < nodes[cur].key) {
                if (nodes[cur].left < 0) { nodes[cur].left = count; break; }
                cur = nodes[cur].left;
            } else {
                if (nodes[cur].right < 0) { nodes[cur].right = count; break; }
                cur = nodes[cur].right;
            }
        }
    }
    uint64_t acc = 0;
    for (int r = 0; r < 4; r++) acc += (uint64_t)tree_sum(nodes, 0, 1);
    return (int)(acc % 251ULL);
}
