#!/bin/bash
# Compare one shard's two result trees and say whether anything new happened.
#
#   compare.sh <ctp-result-dir> <testkit-result-dir> [label]
#
# Prints a report on stdout. Exit 0 clean, 1 dirty, 2 could not run -- so it can
# drive a loop over shards.
#
# "Clean" means two different things, and the split is the design. The six files
# that carry verdicts must be identical, with the baseline not applied: a rule
# that let one of them differ quietly would hide the only thing this is for.
# Their one exemption is deviations.txt, which matches whole lines literally and
# names every match in the report. The other four carry prose, environment and
# traced output, and go through baseline.txt; whatever matches no rule is
# printed in full.
#
# The operator is a multiset difference rather than diff (only_in, below): diff
# pairs lines inside a hunk, and its output gives no way to tell such a pair from
# a real difference.
set -u
# Bytes, whatever the locale: see normalize.sh.
export LC_ALL=C

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
normalize=$here/../normalize.sh
rules=$here/baseline.txt
deviations=$here/deviations.txt

if [ $# -lt 2 ]; then
  echo "usage: compare.sh <ctp-result-dir> <testkit-result-dir> [label]" >&2
  exit 2
fi
old=$1
new=$2
label=${3:-$(basename "$old")}

for d in "$old" "$new"; do
  [ -d "$d" ] || { echo "compare.sh: not a directory: $d" >&2; exit 2; }
done
[ -x "$normalize" ] || [ -r "$normalize" ] || { echo "compare.sh: no normalize.sh beside $here" >&2; exit 2; }

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# only_in <a> <b> prints the lines of a that b does not account for, each as
# many times as a has it more often than b, in a's order; both_in <a> <b> prints
# the lines they share, likewise. On sorted input that is comm -23 and comm -12.
#
# Not comm itself. The comm of uutils coreutils 0.10.0, which is /usr/bin/comm
# on Ubuntu 26.04, takes an empty line followed by one that starts with a tab
# for input out of order, and then pairs lines wrongly: on 2026-12-17 it reported
# 19 and 21 lines between two feedback.log files whose multiset difference is 13
# and 15 (the defect: ../shell-gate-ctp-develop.md section 3-9).
only_in() {
  other=$2 LC_ALL=C awk 'BEGIN { while ((getline l < ENVIRON["other"]) > 0) n[l]++ }
    n[$0] > 0 { n[$0]--; next } { print }' "$1"
}
both_in() {
  other=$2 LC_ALL=C awk 'BEGIN { while ((getline l < ENVIRON["other"]) > 0) n[l]++ }
    n[$0] > 0 { n[$0]--; print }' "$1"
}

# strict says whether a file's verdicts are what it is for. The names carry the
# environment id, so they are matched as patterns rather than listed.
strict() {
  case $1 in
    dispatch_tc_ALL.txt|dispatch_tc_FIN_*.txt) return 0 ;;
    test_status.data|current_task_id)          return 0 ;;
    check_*.log|monitor_*.log)                 return 0 ;;
    *)                                         return 1 ;;
  esac
}

# named_deviations reports which recorded exemptions a strict file used, so an
# exemption is never silent. It re-reads the raw difference kept in $work/raw.
named_deviations() {
  [ -r "$deviations" ] || return 0
  local out="" id line
  while IFS=$'\t' read -r id line; do
    case $id in \#*|"") continue ;; esac
    [ -n "$line" ] || continue
    if LC_ALL=C grep -F -x -q -- "$line" "$work/raw" 2>/dev/null; then out="$out $id"; fi
  done < "$deviations"
  [ -n "$out" ] && echo " (allowed:$out)"
}

echo "=== $label ==="
echo "  CTP      $old"
echo "  testkit  $new"
echo

# ---------------------------------------------------------------------------
# A file only one runner wrote is a finding on its own, and a louder one than
# any line inside a file they both wrote.
# ---------------------------------------------------------------------------
(cd "$old" && ls -1) | LC_ALL=C sort > "$work/files.old"
(cd "$new" && ls -1) | LC_ALL=C sort > "$work/files.new"
missing=$(only_in "$work/files.old" "$work/files.new")
extra=$(only_in "$work/files.new" "$work/files.old")
status=0
if [ -n "$missing" ] || [ -n "$extra" ]; then
  echo "FILES THE TWO RUNS DO NOT AGREE ON"
  [ -n "$missing" ] && echo "$missing" | sed 's/^/  only CTP:     /'
  [ -n "$extra" ]   && echo "$extra"   | sed 's/^/  only testkit: /'
  echo
  status=1
fi

# ---------------------------------------------------------------------------
# Timing, from what the runners already record. Not part of the comparison.
# ---------------------------------------------------------------------------
times() {
  # init.sh closes every case with "<time>----<dir>--- time=<seconds>".
  local f
  f=$(ls "$1"/test_*.log 2>/dev/null | head -1)
  [ -n "$f" ] || return 0
  grep -oE -- '--- time=[0-9]+' "$f" | grep -oE '[0-9]+'
}
report_times() {
  local name=$1 dir=$2 t
  t=$(times "$dir")
  [ -n "$t" ] || { printf '  %-8s no per-case times\n' "$name"; return; }
  echo "$t" | LC_ALL=C sort -n | awk -v n="$name" '
    { v[NR] = $1; sum += $1 }
    END {
      if (NR == 0) exit
      printf "  %-8s cases %-5d total %5ds   min %3ds  median %3ds  max %4ds  mean %5.1fs\n",
             n, NR, sum, v[1], v[int((NR+1)/2)], v[NR], sum/NR
    }'
}
echo "PER-CASE ELAPSED, as the cases themselves reported it"
report_times CTP "$old"
report_times testkit "$new"
echo

# ---------------------------------------------------------------------------
# Verdicts, case by case. This is the answer the report exists to give, so it
# comes before the forty thousand lines of file difference that follow from it:
# two runs that disagree about five cases disagree about everything those five
# printed, and reading that as forty thousand findings is how a real one gets
# missed.
#
# Left and right are whatever was passed. Pointing both at the same runner is
# how the corpus's own reproducibility gets measured, and a case that one runner
# cannot reproduce against itself cannot be evidence that two runners differ.
# ---------------------------------------------------------------------------
verdicts() {
  local f
  f=$(ls "$1"/feedback.log 2>/dev/null | head -1)
  [ -n "$f" ] || return 0
  awk '/^\[(OK|NOK)\]/ {
         v = ($1 == "[OK]:") ? "OK" : "NOK"
         for (i = 1; i <= NF; i++) if ($i ~ /\.sh$/) { print $i "\t" v; break }
       }' "$f" | LC_ALL=C sort
}
verdicts "$old" > "$work/v.old"
verdicts "$new" > "$work/v.new"
# A side with no verdict at all ran nothing, and two such sides agree about
# nothing: two empty trees used to come out clean, and a resumed run skipped
# them. A wrapper that refuses to start does exactly that to both runners. Such
# a report is dirty, and shard.sh runs it again on resume.
if [ ! -s "$work/v.old" ] || [ ! -s "$work/v.new" ]; then
  echo "VERDICTS"
  [ -s "$work/v.old" ] || printf '  %-8s no verdict at all: the runner, or what started it, failed\n' CTP
  [ -s "$work/v.new" ] || printf '  %-8s no verdict at all: the runner, or what started it, failed\n' testkit
  echo
  status=1
fi
if [ -s "$work/v.old" ] && [ -s "$work/v.new" ]; then
  echo "VERDICTS"
  printf '  %-8s %s cases\n' CTP "$(wc -l < "$work/v.old")"
  printf '  %-8s %s cases\n' testkit "$(wc -l < "$work/v.new")"
  LC_ALL=C join -t"$(printf '\t')" -a1 -a2 -e MISSING -o 0,1.2,2.2 \
      "$work/v.old" "$work/v.new" 2>/dev/null |
    awk -F'\t' '$2 != $3 { n++; printf "    %-4s %-4s %s\n", $2, $3, $1 } END { exit (n > 0) }' > "$work/vd"
  if [ -s "$work/vd" ]; then
    printf '  %s cases disagree\n' "$(wc -l < "$work/vd")"
    cat "$work/vd"
    status=1
  else
    echo "  every case agrees"
  fi
  echo
fi

# ---------------------------------------------------------------------------
# The comparison itself.
# ---------------------------------------------------------------------------
echo "RESULT FILES"
both=$(both_in "$work/files.old" "$work/files.new")
for f in $both; do
  [ -f "$old/$f" ] && [ -f "$new/$f" ] || continue
  bash "$normalize" < "$old/$f" > "$work/a" 2>/dev/null
  bash "$normalize" < "$new/$f" > "$work/b" 2>/dev/null
  {
    only_in "$work/a" "$work/b" | sed 's/^/< /'
    only_in "$work/b" "$work/a" | sed 's/^/> /'
  } > "$work/d"
  cp "$work/d" "$work/raw"
  n=$(wc -l < "$work/d")
  lines=$(wc -l < "$work/a")

  if strict "$f"; then
    if [ -s "$work/d" ] && [ -r "$deviations" ]; then
      cut -f2- "$deviations" | grep -v '^[[:space:]]*#' | grep -v '^[[:space:]]*$' > "$work/dev"
      LC_ALL=C grep -F -x -v -f "$work/dev" "$work/d" > "$work/d2" || true
      mv "$work/d2" "$work/d"
      n=$(wc -l < "$work/d")
    fi
    if [ "$n" -eq 0 ]; then
      printf '  %-28s %6s lines   identical%s\n' "$f" "$lines" "$(named_deviations "$f")"
    else
      printf '  %-28s %6s lines   VERDICT FILE DIFFERS -- %s lines, baseline not applied\n' "$f" "$lines" "$n"
      sed 's/^/    /' "$work/d"
      status=1
    fi
    continue
  fi

  if [ "$n" -eq 0 ]; then
    printf '  %-28s %6s lines   identical\n' "$f" "$lines"
    continue
  fi
  printf '  %-28s %6s lines\n' "$f" "$lines"
  if awk -v rules="$rules" -f "$here/classify.awk" "$work/d"; then :; else status=1; fi
done

echo
if [ "$status" -eq 0 ]; then
  echo "COMPLETE clean $label"
else
  echo "COMPLETE dirty $label"
fi
exit $status
