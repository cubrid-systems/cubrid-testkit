#!/bin/bash
# ADR-013 normalisation: mask what a run is allowed to differ in, keep everything
# else. Reads a file on stdin, writes the normalised form on stdout.
#
# The date rules mask a date wherever it appears, not only next to a time. Two
# runs an hour and a half apart across midnight differ on every `date` a case
# calls, and the first comparison left 48 such lines standing -- the day and the
# AM/PM half of `Wed Sep  2 11:36:28 PM KST 2026`, which the weekday rule missed
# because it required a zero-padded day and no meridiem.
#
# An elapsed time is masked before the bare numbers are: after them, a
# "time=" of three digits or more was already <NUM> and one of two was
# <ELAPSED>, so the same field read differently by how long the case took.
#
# Bytes, whatever the locale. In a UTF-8 locale GNU grep (3.12) does not print a
# line with a byte that is not UTF-8 -- it says "binary file matches" and goes
# on -- so testkit's lines that carried a case's EUC-KR left the comparison
# without a word, and CTP's, which have U+FFFD there, stood alone. And grep -a:
# a NUL makes even a C-locale grep print nothing of the file at all.
#
# The case-tree kill's pid list is folded into one token before the numbers are
# masked: how many processes a timed-out case had running when the monitor
# killed it is a matter of when, in a 3-second poll, the kill came. A list of
# none is left as it is -- a kill that selected nothing is what this comparison
# first caught -- and so is anything after the list, such as a space.
#
# Two more lists are folded for the same reason. write_nok greps every server
# error log of the case for 'Internal Error', and a log is named for the minute
# its server started: a case that crosses a minute on one runner lists one more.
# How many such lines there are -- one per failed check -- still shows. And bash
# reports a killed background job with its pid right-aligned in five columns.
export LC_ALL=C
sed -E \
  -e 's/(KILL TESTCASE TREE \([^)]*\)):( ?[0-9]+)+/\1:<PIDS>/g' \
  -e "s/^(\+\+ grep 'Internal Error') .*/\1 <LOGS>/" \
  -e 's/(: line [0-9]+:) +[0-9]+ Killed +/\1 <PID> Killed /' \
  -e 's#/data/cub_sys/projects/regr#<ROOT>#g' \
  -e 's#/tmp/[^ ]*#<TMP>#g' \
  -e 's/(Mon|Tue|Wed|Thu|Fri|Sat|Sun) [A-Z][a-z]{2} +[0-9]{1,2} [0-9]{2}:[0-9]{2}:[0-9]{2}( (AM|PM))? [A-Z]{3,4} [0-9]{4}/<DATE>/g' \
  -e 's/[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2}/<DATE>/g' \
  -e 's/[0-9]{4}-[0-9]{2}-[0-9]{2}/<DATE>/g' \
  -e 's/_[0-9]{8}_[0-9]{4}/_<STAMP>/g' \
  -e 's/\b[0-9]+ seconds\b/<ELAPSED> seconds/g' \
  -e 's/Elapse Time:[0-9]+/Elapse Time:<ELAPSED>/g' \
  -e 's/(time=")[0-9.e+-]+"/\1<ELAPSED>"/g' \
  -e 's/(timestamp=")[^"]*"/\1<DATE>"/g' \
  -e 's/(hostname=")[^"]*"/\1<HOST>"/g' \
  -e 's/^Hostname: .*/Hostname: <HOST>/' \
  -e 's/\bpid[= ][0-9]+/pid=<PID>/gi' \
  -e 's/\b(duration|time)=[0-9]+/\1=<ELAPSED>/g' \
  -e 's/\b[0-9]{3,7}\b/<NUM>/g' \
  -e 's/\b1[0-9]{9}\b/<EPOCH>/g' \
  -e 's/\b[0-9]{2}:[0-9]{2}:[0-9]{2}\b/<TIME>/g' \
  -e 's/\b[0-9]{8}_[0-9]{4}\b/<STAMP>/g' \
  -e "s/'\[' [0-9]+ -gt/'[' <ELAPSED> -gt/g" \
  | grep -avE '^#' \
  | grep -avE '^(unix|tcp|tcp6|udp|udp6|raw|netlink|Netid|Proto|Active|RefCnt|key |------|[0-9]+ +[0-9]+ +[?a-zA-Z]|UID +PID|[a-z_]+ +[0-9]+ +[0-9]+ )' \
  | LC_ALL=C sort
