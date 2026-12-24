#!/usr/bin/env bash
# Runs each cross-compiled Pill program and its C version, and compares exit codes.
#   same_answers.sh <dir with linux/*.elf and probes/*.elf>
set -euo pipefail
elf=$1
root=$(cd "$(dirname "$0")/../.." && pwd)
# Programs known to be wrong. Fixing one makes this script fail until it is removed here.
known_wrong=" mandel "   # float literals are parsed as 32-bit

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
count=0
bad=0
for set in linux probes; do
  for src in "$root/benchmarks/$set"/*.c; do
    name=$(basename "$src" .c)
    gcc -O2 -ffp-contract=off -o "$tmp/c" "$src"
    cp "$elf/$set/$name.elf" "$tmp/pill"
    chmod +x "$tmp/pill"
    want=0; timeout 30 "$tmp/c" || want=$?
    got=0; timeout 30 "$tmp/pill" || got=$?
    count=$((count + 1))
    if [[ $known_wrong == *" $name "* ]]; then
      if [[ $got == "$want" ]]; then
        echo "FIXED  $name: remove it from known_wrong in $0"
        bad=$((bad + 1))
      else
        echo "known  $name: Pill $got, C $want"
      fi
    elif [[ $got == "$want" ]]; then
      echo "ok     $name: $got"
    else
      echo "WRONG  $name: Pill $got, C $want"
      bad=$((bad + 1))
    fi
  done
done
[[ $count -gt 0 ]] || { echo "no programs found"; exit 1; }
echo "$count programs, $bad problems"
[[ $bad == 0 ]]
