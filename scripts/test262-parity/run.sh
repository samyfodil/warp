#!/usr/bin/env bash
# Regenerate the test262 V8-parity diff. Requires: the test262 corpus at $TEST262_ROOT (default
# /tmp/test262) and `node` on PATH. Produces docs/PARITY_REPORT.md.
#
#   1. our verdict over the whole corpus  -> /tmp/corpus_all.txt   (one bucket per test)
#   2. Node's verdict on everything we don't pass -> /tmp/node_verdicts.txt
#   3. join + categorize -> docs/PARITY_REPORT.md  (actionable gap = Node-pass AND we-fail)
set -e
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"
echo "[1/3] running the whole corpus through our engine (~3-5 min)..."
WARP_CAP_MEM=12G ZZ_CORPUS_OUT=/tmp/corpus_all.txt scripts/cap -- \
  go test ./internal/test262/ -run TestZZCorpus -count=1 -timeout 90m >/tmp/corpus_run.log 2>&1
echo "[2/3] Node verdict on the non-pass set..."
awk -F'\t' '$1!="pass"{print $2}' /tmp/corpus_all.txt > /tmp/nonpass.txt
node scripts/test262-parity/node-verdicts.mjs /tmp/nonpass.txt > /tmp/node_verdicts.txt
# the vm-context runner SKIPs module/async tests (no event loop / module resolution); run THOSE in real
# Node subprocesses (node-verdicts-heavy.mjs), then merge so every test gets a Node verdict.
grep -P '^SKIP\t' /tmp/node_verdicts.txt | cut -f2 > /tmp/skipped.txt
node scripts/test262-parity/node-verdicts-heavy.mjs /tmp/skipped.txt > /tmp/heavy_verdicts.txt
grep -vP '^SKIP\t' /tmp/node_verdicts.txt > /tmp/node_verdicts_merged.txt
cat /tmp/heavy_verdicts.txt >> /tmp/node_verdicts_merged.txt
echo "[3/3] report -> docs/PARITY_REPORT.md"
python3 scripts/test262-parity/report.py /tmp/corpus_all.txt /tmp/node_verdicts_merged.txt "$ROOT/docs/PARITY_REPORT.md"
