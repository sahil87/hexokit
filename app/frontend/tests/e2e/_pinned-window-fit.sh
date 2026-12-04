#!/bin/sh

# Wait for the harness to pin the window before painting at its bottom.
read -r ready
i=1
while [ "$i" -lt 49 ]; do
  printf '\033[%s;1H%02d  Long terminal output in a wide pinned window. Each line extends beyond the smaller viewer.' "$i" "$i"
  i=$((i + 1))
done
printf '\033[49;1H%s\r' "$1"
exec sleep 600
