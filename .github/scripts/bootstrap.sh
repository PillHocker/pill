#!/usr/bin/env bash
# Native Linux 3-stage self-hosting bootstrap for Pill (zero Windows / LLVM / C dependencies).
# Usage: bash .github/scripts/bootstrap.sh [-o ./pillc]
set -euo pipefail

OUT="./pillc"
while [[ $# -gt 0 ]]; do
    case "$1" in
        -o|--out)
            OUT="$2"
            shift 2
            ;;
        *)
            OUT="$1"
            shift
            ;;
    esac
done

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

cd "$ROOT/bootstrap"
go run . build --target=linux "$ROOT/compiler/main.pill" -o "$TMP/stage1"
chmod +x "$TMP/stage1"

cd "$ROOT"
"$TMP/stage1" build "$ROOT/compiler/main.pill" -o "$TMP/stage2"
chmod +x "$TMP/stage2"
"$TMP/stage2" build "$ROOT/compiler/main.pill" -o "$TMP/stage3"
chmod +x "$TMP/stage3"

H2="$(sha256sum "$TMP/stage2" | awk '{print $1}')"
H3="$(sha256sum "$TMP/stage3" | awk '{print $1}')"
if [[ "$H2" != "$H3" ]]; then
    echo "bootstrap mismatch: stage2=$H2 stage3=$H3" >&2
    exit 1
fi

cp "$TMP/stage3" "$OUT"
chmod +x "$OUT"
SIZE="$(stat -c%s "$OUT")"
echo "Stage 2 and stage 3 are identical: $H3 ($SIZE bytes)"
