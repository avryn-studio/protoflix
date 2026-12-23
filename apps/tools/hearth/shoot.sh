#!/bin/sh
# Runs one page of the bench in a hidden Chrome with a new profile each time, until it writes "done" or "error" in
# out/log.txt.   sh shoot.sh 'bake.html?w=960&auto=16' [seconds]
cd "$(dirname "$0")" || exit 1
mkdir -p out; rm -f out/log.txt out/f0000.jpg   # never an old picture for a new one
ME=pf-hearth-$$
CHROME=${CHROME:-"/c/Program Files/Google/Chrome/Application/chrome.exe"}
"$CHROME" --headless=new --user-data-dir="$(cygpath -w "$TEMP")\\$ME" --no-first-run --use-angle="${ANGLE:-d3d11}" \
  --force_high_performance_gpu --ignore-gpu-blocklist --enable-unsafe-webgpu --disable-background-timer-throttling "http://localhost:8765/$1" >/dev/null 2>&1 &
i=0
while [ $i -lt "${2:-60}" ]; do
  sleep 1; i=$((i + 1))
  grep -qE '^(done|error)' out/log.txt 2>/dev/null && break
done
cat out/log.txt; echo " (${i}s)"
# Only the browser of this bench: found by its own profile.
powershell -NoProfile -Command "Get-CimInstance Win32_Process -Filter \"Name='chrome.exe'\" | Where-Object { \$_.CommandLine -like '*$ME*' } | ForEach-Object { Stop-Process -Id \$_.ProcessId -Force -ErrorAction SilentlyContinue }"
sleep 1; rm -rf "$(cygpath "$TEMP")/$ME" 2>/dev/null
grep -q '^done' out/log.txt 2>/dev/null
