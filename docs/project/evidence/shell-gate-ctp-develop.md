# The shell gate against CTP develop: `_01_utility`

- **Date:** 2026-12-17
- **What this is:** ADR-013's comparison of testkit with CTP develop over the whole of
  `shell/_01_utility` (33 shards, 222 cases); the defects in the comparison's own harness that
  eight runs found on the way, each fixed on this branch (§3); and the one way the runners
  themselves differ, which the pull request on `sync/ctp-output-form` fixes (§4-1).
- **Versions:** testkit `395845f` (main `f036d33` and PR #53, the JUnit report in develop's form);
  CTP develop `01c8d8f6`; corpus `cubrid-testcases-private-ex` develop `3c285e0e7`; patches
  `cubrid-testkit-patches` `a2b682a`; engine `11.5.0.3520-71fa3bc`, `optdebug`, built without
  cubridmanager, so `service=server,broker` for both runners.
- **Where:** one test host, Ubuntu 26.04, glibc 2.43, 16 cpus, util-linux 2.41, uutils coreutils
  0.10.0, GNU grep 3.12. Each runner ran in
  `compare/in-ns.sh`, CTP first and then testkit, per shard (`compare/shard.sh`).

---

## 1. Result

**Every one of the 222 cases agrees.** In run 6, 31 shards agree on every case. In the other two,
three cases disagree because `shard.sh` hands testkit the tree CTP's run left (§3-8):
`_36_cub_master/cbrd_27511`, `_38_csql/csql_history` and `_38_csql/csql_commit_rollback`. Run
again from the tree as shipped, with the tree put back between the runners, every case of both
shards agrees.

**The files that carry verdicts are identical** in every shard and every clean rerun, except where
they follow from the three verdicts above; and in the timeout probes. Run 6's differs because a
case breaks the engine when it is killed and the runners do not take the cases in the same order
(§3-11, §4-4); run 8's only in `monitor_local.log`, where testkit leaves a space after the
case-tree kill's pid list (§4-1), as it did in run 6's.

**22 of the 33 shards come out `COMPLETE clean`**, counting the two that disagreed by their clean
reruns: every line of every file is identical or under a baseline rule with a named cause. The
other 11 agree on every verdict and carry lines no rule explains:

| Cause | Shards | |
|---|---|---|
| CTP's reader rewrites a script's output and testkit kept the bytes: U+FFFD, `\r`, trim | `_01_sqlx` `_14_lockdb` `_15_backupdb` `_16_restoredb` `_17_loaddb` `_18_unloaddb` `_19_loaddb_parameter` `_38_csql` `_40_broker` | §4-1; fixed in `sync/ctp-output-form` |
| Values the clock or the run's history decides | `_11_killtran` `_15_backupdb` `_16_restoredb` `_32_uc` `_38_csql` `_40_broker` | §4-3 |

**A timeout is handled the same way by both runners**: in run 8 the probe's case timed out on both,
was not retried, and the monitor logged the same lines, but for the space in §4-1. The probe of the
earlier runs was the wrong one, and the reason is in §3-11.

## 2. The runs

| | Harness | What happened | Used for |
|---|---|---|---|
| 1 | the wrapper of `regression-shell.md` §6, `HOME` the user's | Both runners source `~/.bash_profile` before every script, and the user's set `CUBRID` to the test host's `~/CUBRID`: the runners' snapshot, their restore between cases and every case ran against that install. Stopped; the by-products that were certainly the run's were removed | nothing |
| 2 | `HOME` the run's own, the real home read-only, `exec "$@"` | testkit was PID 1 of the namespace and reaped nothing: every `cubrid server stop` under testkit waited for a zombie until the case timed out, 0 stops against CTP's 7, 6018 s against 298 s on `_03_start_server` | nothing |
| 3 | a shell at PID 1 | Five sample shards. Valid as a run, but its logs showed testkit starting every case from the conf CTP's last case had left in `$CUBRID` (§3-3) | the decision to run everything |
| 4 | §3-1 to §3-5 | All 33 shards and the timeout probe. 29 shards and the probe agree on every case; 5 cases in 4 shards do not. Four of the five are the tree CTP's run left (§3-8); `_40_broker/broker.sh` is settled by run 6 (§4) | §3-6 to §3-9 |
| 5 | §3-1 to §3-9 | First `_36_cub_master` under run 4's wrapper with the tree put back between the runners (`shard-clean.sh`): every case agrees, `cbrd_27511` included. Then stopped, for §3-10 | §3-8 |
| 6 | §3-1 to §3-10 | Smoke (`_05_commdb`), all 33 shards, `_03_start_server` at 60 seconds, and a clean rerun of each shard that disagreed. Every case agrees (§1); the probe does not, for a reason in the corpus (§3-11) | §1, §4 |
| 7 | §3-1 to §3-10 | The probe chosen again: `_07_addvoldb` at 30 seconds, through `shard.sh`. The timed-out case left its directory half done for testkit's run | §3-11 |
| 8 | §3-1 to §3-12 | The probe through `shard-clean.sh`, with testkit `395845f` and with `sync/ctp-output-form`; and that fix on `_15_backupdb`, `_01_sqlx` and `_38_csql` | §1, §4-1 |

## 3. What the harness got wrong

Each item is a way the two runners did not start from the same place, or did not run as they do
on a QA machine. A distortion that reaches both runners alike makes them agree about nothing; one
that reaches them differently makes a difference that is the harness's. Both were found.

### 3-1. The user's profile (run 1)

Both runners source `~/.bash_profile` in front of every script they run, as CTP always has. The
wrapper of `regression-shell.md` §6 left `HOME` alone, so on a host whose profile sets `CUBRID`
the runners take that install whatever the caller exported: the snapshot
(`cp -r ${CUBRID} ~/.CUBRID_SHELL_FM`), the restore between cases (`rm -rf $CUBRID/conf/*` and
the rest) and every case ran against the test host's own `~/CUBRID`.

**Now** `compare/in-ns.sh` sets `HOME` to `$GATE/home`, whose profile is the run's; refuses to start
when that profile's `CUBRID` or `CUBRID_DATABASES` lies outside `$GATE` or differs from the
caller's; and mounts the real home read-only, entering the start directory again through that
mount, so whatever still reaches the home fails instead of changing it.

### 3-2. testkit at PID 1 (run 2)

`exec "$@"` made the runner PID 1 of its PID namespace, and PID 1 inherits every orphan:
`cub_server` is one once it daemonizes. CTP's PID 1 was `bash ctp.sh`, which reaps; testkit reaps
only in a namespace it made itself (`contain.Init`). The server stayed a zombie, `cub_commdb -S`
polled `kill(pid, 0)` on it, and every `cubrid server stop` under testkit waited out the case.
This is `smoke-217.md` §4 again: that page found it, and `regression-shell.md` §6 still printed
the recipe with `exec`, which now carries a correction.

**Now** a shell stays PID 1 and runs the runner as a child.

### 3-3. The engine the second runner starts from (run 3)

Each runner snapshots `$CUBRID` when it starts and restores from the snapshot between cases. Both
ran on one `$CUBRID`, CTP first, so testkit's snapshot was the engine as CTP's last case had left
it: in run 3, `[ -f $CUBRID/conf/cubrid.conf.org ]` was true for every case testkit ran, because
one of CTP's cases had made that file, and the other branch of that test was among
`_03_start_server`'s 21 new lines.

**Now** `ENGINE_TAR`, a tar of the engine as installed: `shard.sh`, `shard-clean.sh` and
`selfcheck.sh` unpack it over a deleted `$CUBRID` before each runner (`compare/engine-reset.sh`),
and only when `$CUBRID` and `$CUBRID_DATABASES` both carry the gate's `.compare-scratch` marker.

### 3-4. `hostname -I` (review of run 3's harness)

A new network namespace has only `lo`, and `hostname -I` leaves `lo` out. 102 case scripts of the
corpus call `hostname -I` (§6 has how each count in this page was taken); with an empty answer they fail in the same way on both runners, which is
agreement about nothing.

**Now** the namespace gets a dummy interface at `192.0.2.1`, the address contained slots use
(`internal/contain/slot.go`), and the wrapper stops before the runner if it cannot add one.

### 3-5. `databases.txt` (review of run 3's harness)

The first engine reset emptied `$CUBRID_DATABASES` down to nothing. testkit's snapshot step
creates a missing `databases.txt` (`internal/runner/shellsuite/deploy.go`); CTP's does not. The
reset would have made a difference that only one runner could see.

**Now** the reset leaves an empty `databases.txt`.

### 3-6. The runner was root (run 4)

The namespace needs a user namespace to mount anything, and the wrapper mapped the user to root
in it, as testkit's contained mode does (`internal/contain/contain.go`). As root, the runner was
not `$USER`, and four things followed:

- `ps -u $USER` and `ipcs | grep $USER` select nothing. Both runners clean up between cases with
  them, so neither cleaned up, and what one case left running reached the next. The two runners
  do not take a shard's cases in the same order (CTP in directory order, testkit sorted), so the
  next case was not the same one on each side. In run 4, `_40_broker/broker.sh` failed its first
  attempt under CTP ("Broker[query_editor] is not running") and passed the retry; under testkit,
  after a different case, it passed at once.
  `smoke-217.md` §3 found the empty sweep and left the fix open, because the one it saw,
  `USER=root`, changes what the cases read.
- The 66 case scripts that select processes or memory by `$USER` agree about nothing, and some
  pass without testing anything. `_15_backupdb/itrack_10004` looks for its `cubrid unloaddb` with
  `ps -f -u $USER`, kills nothing, and its check that the process is gone passes at once: both
  runners said `OK` while the trace read `pid=`, `kill -9` with no argument, and
  `test_exec_command '[ 0 -eq 0 ]'`. Run as the user, the same lines find the processes and kill
  them: in run 6 CTP's four lookups found two each, and testkit's three of four; the fourth came
  back empty.
  `_36_cub_master/bug_xdbms40` fails on both for the same reason.
- `tar` run by root restores the archive's owners. Every case with an archive of its own is
  unpacked by the init script, and `_40_broker/broker.sh`'s, whose files belong to uid 510, printed
  "Cannot change ownership to uid 510" on both runners.
- Root reads and writes a file its owner made unreadable or read-only, which 7 case scripts do to
  provoke an error (4 with `chmod 000`, 3 with `400` or `555`), and is what 4 case scripts' `whoami`
  would say. Those that select by `whoami` worked, since it said root too.

**Now** the runner runs in a user namespace nested in the one that did the mounts, mapped back to
the user's own uid and gid, with no capabilities. `ps -u $USER` and `ipcs | grep $USER` select the
run's own processes and memory, which the PID and IPC namespaces keep to the run, and `$USER` is
unchanged. PID 1 is out of the cleanup's reach: the kernel drops SIGKILL, and any signal PID 1 has
no handler for, sent to it from inside its own namespace. Each of these is a check in
`compare/in-ns-test.sh` that fails against the previous wrapper, `kill -9 1` from inside among them.

### 3-7. The machine's `/tmp` and `/dev/shm` (run 4)

`cub_master` listens on `/tmp/CUBRID<port>`, and a master that starts unlinks whatever is at that
path (`src/connection/tcp.c`). With the machine's `/tmp`, every case that starts a server would
take over the socket of any other master on the machine at port 1523. The runs also wrote CTP's
`.localexec*.sh` scripts and the JVM's `hsperfdata_root` into the test host's `/tmp`, and a run
that was stopped, or a JVM killed with its namespace, left them there; the isolation check after
a run looked at the home only, and missed them. After run 4 two such files were left, both
naming the run's paths or a JVM of its namespace, and were removed by name; nothing was left in
`/dev/shm`. POSIX shared memory is a file in `/dev/shm`, which an IPC namespace does not
separate.

**Now** each invocation of the wrapper binds an emptied `$GATE/tmp` over `/tmp`, and mounts a new
tmpfs on `/dev/shm` as contained slots do, so neither runner finds what the other left there.
Contained slots keep the machine's `/tmp` and move only the master's socket, with `CUBRID_TMP`;
both runners run uncontained here, and a variable would be one more thing the cases see
differently from a QA machine. The check after a run lists the user's files in the machine's
`/tmp` and `/dev/shm` too.

### 3-8. The tree the second runner starts from (run 4)

`shard.sh` runs both runners over the same tree, in place, and the cases write beside themselves.
What CTP's run left in a case directory, testkit's run found. `shard-clean.sh` was written for
this and is described next to it in `compare/README.md`; run 4 is what it is for:

- `_24_compactdb/compactdb_basic`: CTP's `cubrid deletedb testdb2` found the volume in use by a
  `compactdb` the case had put in the background, so `testdb2_*` stayed in the case directory, and
  testkit's `cubrid createdb testdb2` failed with "Volume ... already exists".
- `_38_csql/csql_history` and `_38_csql/csql_commit_rollback`: their expect scripts write
  `log_file output.log`, which appends, and nothing removes the file. testkit counted 8 and 2 lines
  where CTP counted 4 and 1.
- `_36_cub_master/cbrd_27511`: under testkit, after CTP's run, the server it starts never
  registered with the master in 60 seconds, twice. The case hides `createdb`'s and the server's
  output. Run 5 ran the shard again under the same wrapper with the tree put back between the
  runners and nothing else changed, and every case of the shard agrees.

**Now** a shard whose verdicts differ is run again by `shard-clean.sh`, from the tree as shipped
rather than as `shard.sh` left it: `shard-clean.sh` snapshots the tree it is given.

### 3-9. `comm` (run 4)

`compare.sh` took the difference between two normalised files with `comm`. On the test host and
on the machine the reports were read on, `/usr/bin/comm` is uutils coreutils 0.10.0, which takes
an empty line followed by one that starts with a tab for input out of order (`sort -c` and a byte
comparison both say it is in order) and then pairs lines wrongly:

```
$ printf '\n\tb\nc\n' > x; printf '\tb\nc\n' > y; LC_ALL=C comm -23 x y
comm: file 1 is not in sorted order
                       <- the empty line, which is right
	b                  <- and this, which y has
```

Recomputed with a multiset difference, run 4's reports change in their `NEW` counts and nowhere
else: `_42_diagdb` 9035 to 1, `_16_restoredb` 999 to 63, `_03_start_server` 13 to 1, the timeout
probe 42 to 6, and by a few dozen lines `_40_broker` and `_38_csql`. No verdict and no strict file changes, and every verdict table matches one
recomputed independently, since case paths are never empty.

**Now** `compare.sh` computes the difference in `awk` (`only_in`, `both_in`). Checked against a
multiset difference in Python on 300 random inputs made of empty lines, tab-led lines and
duplicates.

### 3-10. The review of the wrapper

An independent review of §3-6 and §3-7 found nothing of high severity, and these, each now refused
or closed, with a check in `compare/in-ns-test.sh` that fails on the wrapper before it. Run 5 was
stopped for them:

- **What the runner reads under `/tmp`.** Only `$GATE` and the start directory were checked. A
  `TMPDIR` under the machine's `/tmp` does not exist inside, and testkit writes every command's
  script there while CTP's JVM ignores `TMPDIR`: every case would have differed. `TMPDIR` is now
  unset inside, and an argument or a logical start directory under `/tmp` is refused.
- **`unshare --map-user`** is in util-linux 2.41 and not in Rocky 8's 2.32.1 (both read from
  `unshare --help`; the versions between were not looked at). The wrapper now stops with 96 before it starts, rather than failing both
  runners alike.
- **`TESTKIT_CONTAIN=1`** would make testkit map itself to root inside, and only testkit. Refused.
- **A case's `kill 0`** reached the shell that started the wrapper, since PID 1 stayed in the
  caller's process group. PID 1 now leads a session of its own, and the namespace ends when
  `unshare` does (`--kill-child`). Out of the caller's group, the runner no longer heard a Ctrl-C
  or a SIGTERM meant for it, which a second review measured, so the wrapper now takes INT, TERM
  and HUP itself, ends the namespace, and ends on the same signal; a SIGKILL to the wrapper reaches
  `unshare` as its parent-death signal. The wrapper starts `unshare` with job control on, because
  bash starts a background command with SIGINT ignored otherwise, and the runner and every case
  would inherit that: a case's `kill -s 2` would do nothing.
- **PID 1's command line** carried the whole wrapper script and the runner's arguments, and a case
  that greps `ps -ef` saw it. It is now `bash /dev/fd/3`; the runner's command comes in the
  environment. Run 6 ran the revision before this and the signal handling above, in which it was
  `bash <path of in-ns.sh>`, a path with no word any case of `_01_utility` selects by: what a
  case sees did not change between the two.
- **`$GATE/tmp`** was emptied before the profile checks that might refuse `$GATE`. It is now
  emptied after them.
- **Two empty result trees** came out of `compare.sh` as `COMPLETE clean`, which is what a wrapper
  refusing both runners produces. A side with no verdict now makes the report dirty and says so,
  and `shard.sh` runs such a shard again on resume. This one was older than the wrapper.
- **Smaller ones:** an empty command is refused; the first stage runs only as PID 1; an absolute
  argument under `/tmp` is refused whether or not it exists yet (one in `--opt=` form, or relative,
  is not looked at).
- **A third review** found that a signal the caller already ignored -- a driver that puts the
  wrapper in the background ignores SIGINT -- reached the runner ignored, which bash cannot undo:
  the runner now starts through `env --default-signal`. It also found that the wrapper returns
  when `unshare` is reaped, a moment before the namespace's last processes are gone.

Left as they are, because the corpus uses none of them: `/var/tmp`, `/run/user/<uid>` and the
machine's `/dev/mqueue` are still shared.

### 3-11. The timeout probe (runs 6 and 7)

The probe of runs 4 and 6 was chosen on run 3's timings (run 3's own was `_13_checkdb` at 10
seconds): at 60 seconds, `_03_start_server`'s `itrack_10003` and `itrack_10004` (115-120 s) time
out and every other case (30 s at most) does not. It agreed, and it tested less than it seemed to: the monitor's case-tree kill selected
nothing (§3-6), so a "timed-out" case went on running after its verdict was written.

In run 6's clean rerun of the probe, with the kill working, every case after the first timeout
timed out too, on both runners. (In the `shard.sh` probe before it, testkit's `itrack_10001`
failed in seconds instead, on the directory CTP's run had left: the effect run 7 then showed.) `itrack_10003` moves `$CUBRID/vm/pl_server.jar` into its own directory, starts a server
that cannot start its PL server, and moves the jar back at the end, 118 seconds in. Killed at 60,
it leaves the engine without the jar, and every later server start waits for a PL server that
cannot come up. The traces show it: in the timeout run each runner moved the jar out once and
never back; in the normal run both moved it out and back, and `itrack_10005` did the same. A QA
machine would do the same; it is the corpus, not either runner. The probe disagreed only because
the runners do not take the cases in the same order (§4-4): under testkit `itrack_10001` ran
before `itrack_10003`, under CTP after it.

**Now** the probe is `_07_addvoldb` at 30 seconds: `itrack_10003` runs 91 seconds and touches
nothing of the engine, and the shard's other two cases run 14 seconds at most on databases of
their own. Run 7 ran it through `shard.sh` and found that a killed case leaves its directory half
done, which testkit's run then finds: the probe runs through `shard-clean.sh`.

### 3-12. Normalisation (run 8)

Four things in `normalize.sh`, none of which changes a verdict:

- **The locale.** In a UTF-8 locale GNU grep (3.12) does not print a line with a byte that is not
  UTF-8; it says "binary file matches" and goes on. testkit's lines that carried a case's EUC-KR
  left the comparison without a word, and CTP's, with U+FFFD at the same place, stood alone. Both
  scripts now set `LC_ALL=C`, and grep reads with `-a`: a NUL makes even a C-locale grep print
  nothing of a file at all. Recomputed, nine of run 6's reports gain the lines they had lost
  (`_19_loaddb_parameter` 38 to 76), no report changes its verdicts, and no clean shard turns
  dirty.
- **The case-tree kill's pid list** is folded into one token. How many processes a timed-out case
  had running when the monitor killed it depends on where in a 3-second poll the kill came: run 7
  killed two under CTP and one under testkit. A list of none stays as it is, since a kill that
  selects nothing is what this comparison first caught, and whatever follows the list, such as a
  space, still shows.
- **Two more lists.** write_nok greps every server error log of the case for `Internal Error`, and
  a log is named for the minute its server started, so a case that crosses a minute on one runner
  lists one more; the list is folded, and how many such lines there are -- one per failed check --
  still shows. bash reports a killed background job with its pid right-aligned in five columns;
  the pid and its padding are folded. A review found that baseline rules first written for these
  also covered lines they had no cause for, so they are normalised instead.
- **An elapsed time is masked before the bare numbers are.** Afterwards, a `time=` of three digits
  or more had already become `<NUM>`, and one of two digits `<ELAPSED>`, so the same field read
  differently by how long the case took.

## 4. Every remaining difference, and why

### 4-1. What the runners do differently: CTP's reader

CTP runs a local script through `LocalInvoker.exec`, which reads its output with an
`InputStreamReader` in the JVM's default charset (UTF-8 here) and a `BufferedReader`, and appends
each line with `"\n"`; `SSHConnect.extractOutput` then trims the result. testkit kept the bytes.
Three differences follow, and the gate found each:

| | CTP | testkit | Where |
|---|---|---|---|
| a byte that is not UTF-8 | U+FFFD | the byte | the EUC-KR in csql's Korean messages and in cases' own `sed` expressions: `_01_sqlx`, `_14_lockdb`, `_16_restoredb`, `_17_loaddb`, `_18_unloaddb`, `_19_loaddb_parameter`, `_38_csql`, `_40_broker` |
| `"\r"` | ends a line | kept | `loaddb -v` draws its progress with `"\r"`: `_15_backupdb`'s `test_local.log`, 116,341 lines under CTP and 5,581 under testkit; part of `_17_loaddb` and `_38_csql` |
| the ends of the output | trimmed | kept | the monitor's `KILL TESTCASE TREE (x.sh):<pids>` kept the space after the last pid, in `monitor_local.log`, a verdict file |

The user decided to reproduce the conversion, and `sync/ctp-output-form` does, in the one function
every script of the shell task goes through; over SSH, where CTP decodes and trims but reads no
lines, it does the same. Run 8 ran that change (merged into `395845f` for the run) against CTP:

| | testkit `395845f` | with the fix |
|---|---|---|
| `_01_sqlx`, new lines | 12 | 0, clean |
| `_15_backupdb`, new lines | 111,656 | 414 (§4-3) |
| `_38_csql`, clean rerun, new lines | 44,024 | 512 (§4-3) |
| the probe's `monitor_local.log` | differs by the space | identical |

The other six shards were not run again. Every line their reports leave unexplained carries
U+FFFD on CTP's side or the byte on testkit's, or is a `"\r"` line on testkit's side and its pieces
on CTP's, but for the lines in §4-3 and one of `_17_loaddb`'s: a `mkdir` that found the directory
CTP's run had made (§3-8).

### 4-2. The engine a timed-out case leaves

§3-11: `itrack_10003` breaks the engine when it is killed, on any machine. Not a difference
between the runners.

### 4-3. Values the clock or the run's history decides

Each of these differs between two runs of one runner as much as between the runners, and none is
in a verdict file. Three come from CTP's helpers or from bash and occur anywhere: the assignment of
wait_until's deadline, `$SECONDS` plus the wait, has a baseline rule (`wait-deadline`); the server
error logs write_nok lists and a killed job's padded pid are folded by `normalize.sh` (§3-12). The
rest are one or two cases each, and are left as new lines rather than ruled:

- `_11_killtran`: the comparison against wait_until's deadline, `[ $SECONDS -gt 70 ]` against
  `68`. A rule for it would match any small `-gt`.

- `_15_backupdb/itrack_10004` times its own polling with `date +%T.%N`: how many rounds it takes.
- `_38_csql`: csql's statistics (`Avg_time_Log_LZ4_compress`, page-fix counters) and pids.
- `_16_restoredb`: csql's elapsed seconds below ten, which no mask covers.
- `_32_uc`: the throughput the case measured, `Total TPS`.
- `_40_broker`: SysV shared memory ids, handed out in sequence in each runner's own IPC namespace,
  and line numbers in a broker log.
- the probe: how far the timed-out case got before the kill.

### 4-4. The order of a shard's cases

CTP takes a shard's cases in directory order and testkit sorted, so a case can follow a different
case on each side. Two of the disagreements the gate saw came from that: the first attempt of
`_40_broker/broker.sh` in run 4, when the cleanup between cases did nothing (§3-6), and
`itrack_10001` in run 6's probe, on either side of the case that breaks the engine (§3-11). Neither is left once the cleanup acts and
the probe is chosen again. The order is also the order of `<testcase>` elements in the JUnit report,
whose content PR #53 matches to CTP's; whether the order should follow is a question for the freeze
specification, not answered here.

## 5. What this does not cover

- **The rest of the shell corpus.** `_01_utility` is 222 of its cases.
- **Another host.** One run, on Ubuntu 26.04. The wrapper needs `unshare --map-user`, which
  util-linux 2.41 has and Rocky 8's 2.32.1 does not, so it does not run on Rocky 8 as it stands.
- **testkit contained.** Both runners run uncontained in the wrapper's namespace, and
  `TESTKIT_CONTAIN` is refused. Uncontained, testkit keeps CTP's old JVM sweep
  (`[ $isExistPid -eq 0]`, which never matches) by the decision in freeze §11-23, while CTP
  develop's now kills every JVM but its own: a deliberate difference, visible only if a case
  leaves a JVM behind.
- **What a case sees of the runner.** `shard.sh` hands each runner `-c <out>/<shard>/shell.conf`,
  and the shard's name is in that path, so a case that greps `ps -ef` for a word of its own
  shard's name (`csql` in `_38_csql`) also finds the runner: two processes under CTP (`ctp.sh`
  and its JVM), one under testkit. In `_01_utility` that reaches printed lines only.
- **`/var/tmp`, `/run/user/<uid>` and `/dev/mqueue`** are shared with the machine; no case in the
  corpus uses them.
- **Two things a case sees that a QA machine does not show it:** `/tmp` and `/dev/shm` belong to
  the user rather than to root, and `id` lists the user's supplementary groups as `nogroup`.
- **Patched cases in a clean rerun.** The five patched cases (`_07_addvoldb`, `_09_renamedb`,
  `_16_restoredb`, `_17_loaddb`, `_27_emergency_patch_logdb`, one each) run patched on both sides
  in `shard.sh`; `shard-clean.sh` carries no patch.
- **A count of cases.** `compare.sh`'s verdict table has a row per attempt, so a retried case that
  disagrees counts twice: run 6's "2 cases disagree" in `_36_cub_master` and "4" in `_38_csql` are
  one case and two. The page counts cases.
- **Timeouts beyond one case.** The probe is `_07_addvoldb` at 30 seconds, in which one case times
  out. A case that changes the engine and is killed before it puts it back breaks every case after
  it on either runner (§3-11); the probe avoids such a case rather than testing it.
- **The output-form fix everywhere.** Run 8 ran it on three shards and the probe (§4-1).

## 6. Reproducing it

The run directory (`$GATE`) holds the engine, CTP, a JDK 8, the corpus, the patches, the
testkit binary, and these, with `@GATE@` replaced by its path:

```
# env.sh -- what home/.bash_profile sources, and COMPARE_ENV
GATE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
export CTP_HOME=$GATE/CTP init_path=$GATE/CTP/shell/init_path
export CUBRID=$GATE/CUBRID CUBRID_DATABASES=$GATE/databases JAVA_HOME=$GATE/jdk8
export LD_LIBRARY_PATH=$CUBRID/lib:$JAVA_HOME/jre/lib/amd64/server${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}
export PATH=$CTP_HOME/bin:$CTP_HOME/common/script:$CUBRID/bin:$JAVA_HOME/bin:$PATH
export TEST_BIG_SPACE=$GATE/bigspace

# home/.bash_profile
. "@GATE@/env.sh"

# shell-normal.conf (shell-timeout30.conf: testcase_timeout_in_secs=30)
scenario=@GATE@/shell
test_category=shell
testcase_update_yn=no
testcase_retry_num=1
testcase_timeout_in_secs=1200
enable_check_disk_space_yn=false
cubrid_db_charset=en_US
feedback_type=file
```

Then, from `$GATE`, with `H` the `compare/` directory:

```
sed -i 's/^service=server,broker,manager$/service=server,broker/' CUBRID/conf/cubrid.conf
touch CUBRID/.compare-scratch databases/.compare-scratch
tar -cf engine.tar -C CUBRID .
tar -cf corpus.tar shell
export GATE COMPARE_ENV=$GATE/env.sh TESTKIT=$GATE/testkit WRAP=$H/in-ns.sh \
       PATCHES=$GATE/patches/shell ENGINE_TAR=$GATE/engine.tar
bash $H/shards.sh $GATE/shell/_01_utility 40 > out/shards.txt
while read -r n path; do
  CONF=$GATE/shell-normal.conf bash $H/shard.sh "$path" $GATE/out/normal
done < out/shards.txt
# the timeout probe, with the tree put back between the runners (§3-11):
CONF=$GATE/shell-timeout30.conf bash $H/shard-clean.sh $GATE/shell/_01_utility/_07_addvoldb $GATE/out/probe
# a shard that disagrees, from the tree as shipped:
rm -rf shell/_01_utility/<shard> && tar -xf corpus.tar shell/_01_utility/<shard>
CONF=$GATE/shell-normal.conf bash $H/shard-clean.sh $GATE/shell/_01_utility/<shard> $GATE/out/clean-normal
```

The counts in §3, over the corpus at `3c285e0e7`, every case script:

```
git grep -l -E 'hostname -I' 3c285e0e7 -- 'shell/*/cases/*.sh' | wc -l                     # 102
git grep -l -E 'ps( +-[a-zA-Z]+)* +-[a-zA-Z]*u +(\$USER|\$\{USER\}|"\$USER")|ps +-[a-zA-Z]*u(\$USER)|ipcs[^|]*\| *grep +("?\$USER|"?\$\{USER\})|(pgrep|pkill)( +-[a-zA-Z]+)* +-u +("?\$USER|"?\$\{USER\})' \
    3c285e0e7 -- 'shell/*/cases/*.sh' | wc -l                                              # 66
git grep -l -w whoami 3c285e0e7 -- 'shell/*/cases/*.sh' | wc -l                             # 4
git grep -l -E 'chmod +(-[a-zA-Z]+ +)*(0?[0-5][0-7]{2}\b|[ugoa]*[ua][ugoa]*-[rwx]*[rw])' \
    3c285e0e7 -- 'shell/*/cases/*.sh' | wc -l                                              # 7
```
