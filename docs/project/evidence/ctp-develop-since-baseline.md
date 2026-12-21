# CTP develop since the analysis baseline

- **Date:** 2026-12-16
- **What this is:** every change `cubrid-testtools` develop took after the tree this project was analysed
  from, read against what testkit runs itself. It says which changes testkit has to follow, which it
  follows already because it runs CTP's own files, and which never reach it.
- **Range:** the analysis baseline `86992c1b` is a merge on `feature/ai_support` (2026-04-08) whose
  merge-base with develop is `fbd89940` (2026-04-06). Develop's head was `01c8d8f6` (2026-12-15):
  75 commits that are not merges, 22 of them CI redeploying the jars.
- **How it was read:** by commit, file by file, against `internal/`. For the sql executor it was also
  run: `TestkitExecutor.java` compiles against develop's `sql/lib`, and every CQT member it reaches by
  reflection is still there (§2).

---

## 1. What testkit has to follow

| | CTP change | testkit before | Now |
|---|---|---|---|
| 1 | **A timeout is not retried.** `Dispatch.complete` takes `isTimeOut` and leaves a timed-out case alone: a case that hung would hang again (CUBRIDQA-1402, #771) | retried it, so a case that hung once and passed on its retry was an `OK` | **done** — `dispatch.Queue.Complete` takes `timedOut` |
| 2 | **A timeout is resolved once.** One sweep, one feedback entry, and `[RESOLVE] <t> timeout detected ...` in `monitor_<envId>.log`. A sweep that fails is tried again on the next poll (#771) | swept and reported every three seconds for as long as the case ran, which was CTP's behaviour until #771 | **done** — `Monitor.resolve` |
| 3 | **The case's process tree goes before the sweep.** The seeds are processes whose whole argv is `sh <case>.sh` under a wrapper sitting in the case directory; descendants by ppid; `KILL TESTCASE TREE (<case>):<pids>` in the monitor log (CUBRIDQA-1599, #780) | only the sweep, then the process group two minutes later | **done** — `KillCaseScript`. The two-minute escalation stays as the last resort; CTP's is an SSH read deadline 300 seconds after the timeout. Three departures, all in testkit's favour and none visible in a result file: the directory is compared physically (`pwd -P`), so a symlinked scenario path still matches; an empty directory or parent selects nothing; and the worker does not start its next case until the monitor's sweep has finished, because killing the case first frees the worker while the sweep has still to run. CTP has none of the three |
| 4 | **The JVM sweep is repaired.** `[ $isExistPid -eq 0]` becomes `[ $isExistPid -eq 0 ]`, so CTP now kills every JVM but its own (#771) | kept broken on purpose | **done when contained**, by the decision in freeze §11-23. Uncontained it stays broken: a run of this runner has no CTP JVM to spare, so the repaired sweep would kill every JVM the user owns. This is now a deliberate difference from CTP |
| 5 | **The shell JUnit report is renamed and filled in.** `test-<category>.xml` becomes `<os>_<category>.xml`, renamed at the end to `<os>_<category>_<bits>_<build type>.xml` from `cubrid_rel`. `<testsuite>` carries tests, failures, errors, skipped, time, timestamp in GMT, hostname and `<properties>`; `classname` is the case's directory; a timeout is `<error type="Timeout">`, a core `<error type="CoreDump">`; earlier tries of a retried case are `<flakyFailure>`/`<rerunFailure>` (CUBRIDQA-1712, #798; CUBRIDQA-1709, #797) | the pre-#798 form, `internal/feedback/junit.go` | **done** — `internal/junit`, used by `internal/feedback`. The name comes from a `cubrid_rel` asked when the run starts rather than when it ends: the build does not change in between |
| 6 | **The sql and medium JUnit report likewise.** `<os>_<category>_<bits>.xml` becomes `..._<build type>.xml`; the property `build_mode` becomes `build_type`; a case with no answer is `<skipped message="no answer file">`, a core `<error type="CoreDump">`, a wrong answer `<failure type="UnexpectedResult">` (#798, #797) | the pre-#798 form, written in Go by `internal/result/sql.go` | **done** — `internal/junit`, used by `internal/result/sql.go` |

**5 blocked the shell gate.** ADR-013 compares the files both runners write, and a file only one of
them wrote is a finding (`compare/compare.sh`). Against develop's CTP the shell JUnit report had a
different name on each side, so no shard could come out clean. 6 did the same to a rerun of
ADR-017.

Both reports now come from one Go writer, `internal/junit`, held to CTP's bytes and not only its
elements: `internal/junit/testdata/` holds three reports CTP's own `JunitSuite`, `JunitCase` and
`JunitXml` wrote (`gen.sh`), and the tests compare with them byte for byte. That is what gha-ci
needs, since it reads the report line by line, and what ADR-017 needs, since it compares the sql
report byte for byte. Two consequences for the gates:

- the report now carries values that differ between any two runs -- the suite's `timestamp` and
  `time`, and `hostname` across machines. The shell harness's `normalize.sh` already masks `time=`
  and `timestamp=`; the sql comparison (`TestTheRecordsAreCQTs`) now masks the two on the suite
  lines, and needs a reference run from a CTP that has #797.
- the `xml-serialisation` bucket is gone from `compare/baseline.txt`. It excused every difference on
  a `<testcase>` line, because this runner wrote `<testcase .../>` where CTP wrote
  `<testcase ...></testcase>`; with the same bytes on both sides it would only hide a real one.

What an sql failure's CDATA says is not on this list: testkit gets it from CQT's own
`JunitXmlWriter.buildFailureCdata`, so #797's whole-line diffs and its case-insensitive `autocommit`
arrive with the CTP checkout. Only the document around it is testkit's.

## 2. What testkit follows already

testkit runs some of CTP's files rather than rewriting them, and a change to those files reaches a
run through the CTP checkout it is given.

| CTP change | Reaches testkit through |
|---|---|
| `init.sh`: `wait_until` (CUBRIDQA-1657, #785); Korean line numbers in `diff_ignore_lineno` (CUBRIDQA-1461, #776, #777); `finish` removes `./lobfile` (CUBRIDQA-1776, #816) | every shell case sources `$init_path/init.sh` |
| CQT: the consolidated answers — `ConsoleDAO`, `JavaNumberFormat`, `ZeroDateTimeOption` (CUBRIDQA-1704, #820) | `TestkitExecutor` runs each case through CQT's `ConsoleBO.executeSqlFile` |
| `SpTest9`'s `BFILE`/`CFILE` methods (#816) | the sql stages compile `sql/function/stored_procedure/src` from `CTP_HOME` |
| `shell_ci.conf`: retries 0, timeout 1200, no case update (CUBRIDQA-1501, #783; CUBRIDQA-1412) | the configuration is read at run time. With `testcase_update_yn=false` the native runner no longer refuses this file |
| google-java-format over every Java file (CUBRIDQA-1194, #823) | nothing to follow: no behaviour changed |

The sql executor was checked against develop rather than assumed. It compiles against develop's
`sql/lib`, and the members it reaches by reflection all resolve: `ConsoleBO.test`, `configureUtil`,
`dao`, `logId` (on `Executor`), `init`, `buildTest`, `checkDb`, `isPropOn`, `isPropOff`,
`executeSqlFile`, `Test.caseDbMap` and `JunitXmlWriter.buildFailureCdata`. CQT's `JunitXmlWriter` now
needs `cubridqa-common.jar`, which the `Class-Path` of `cubridqa-cqt.jar` already names.

## 3. What does not reach testkit

| CTP change | Why not |
|---|---|
| Test case checkout pinned to the engine's commit time, then to a pin table; `prepare_tc`; `run_git_update` fetches one branch; a failed checkout quits the run (CUBRIDQA-1667, #787; CUBRIDQA-1740, #821; CUBRIDQA-1738, #801; CUBRIDQA-1665, #786; CUBRIDQA-1797, #826) | all of it runs only with `testcase_update_yn=yes`, which the native runners refuse, or in `ext/run_*.sh` and the scheduler, which are axis O |
| Rerun queues and Rerun Fix (CUBRIDQA-1631/1632, #784; CUBRIDQA-1750, #805; CUBRIDQA-1753, #806; CUBRIDQA-1768, #810) | the scheduler and `ext/rerun/`: axis O (`migration-exclusions.md`) |
| JIRA over https (CUBRIDQA-1716, #809); the core-dump comment (CUBRIDQA-1435, #774); coverage builds (CUBRIDQA-1744, #803; CUBRIDQA-1257, #800) | axis O, or a legacy task |
| `strip_unsupported_conf_params` before an HA run (CBRD-26096, #815) | `ext/run_*.sh`, which call `ctp.sh` and so call testkit unchanged once the shim is in |
| FeedbackDB on CTP's own JDBC driver, and the pin of the original run (CUBRIDQA-1534, #779; #821) | `feedback_type=database` is not written by this runner; it says so and writes the file |
| The SSH read deadline and keepalive (#771), the build's own JDBC driver for the master (CUBRIDQA-1793, #824) | CTP's SSH and JDBC plumbing. testkit's channel is its own (`internal/exec/ssh.go`). One part of #771 does carry over: CTP bounds its monitor's own calls at 600 seconds, so a stuck sweep cannot hold the monitor, and the monitor here bounds each of its scripts the same way (`monitorCallLimit`) |
| `sql_by_cci` (CUBRIDQA-1395, #770; #820's `execute.c`; #797's `CciJunitXml`), `cdc_repl` (CUBRIDQA-1141, #790, #791; CUBRIDQA-1784, #819), `jdbc` (CUBRIDQA-1510, #778), the compat runs (CUBRIDQA-1611, #782) | tasks testkit still hands to CTP as a subprocess, so they change with CTP |

## 4. To watch: `ha_repl`

testkit's `ha_repl` is not a port of CTP's (ADR-022) and has no parity gate (ADR-015, amended), so
CTP's changes to it do not carry over as code. Several of them are knowledge about what two nodes
may legitimately disagree on, and a `differ` from this runner on a case that reads the same columns
would be the same thing:

- the salted `_db_password` of a user (CBRD-27432, #788, #792);
- the hidden procedure uuid of a block trigger (CBRD-26076, #808);
- the time columns of the catalog (CBRD-25862, #767, #768).

The runner compares the reads a case makes, not CTP's catalog dump, so these only matter when a case
reads them. CUBRIDQA-1607 (#781) — diff line numbers that shift — is about CTP's expected-diff files,
which this runner does not have.

`ha_repl.conf` and `ha_shell.conf` now set `ha_enable_replication_option=yes` on every node
(CBRD-26096, #814), a hidden parameter that is not on engine develop as of this writing; CTP drops it
for a build that does not know it (#815). A sandbox pair does not set it. `ha_repl.conf` also gained
`testcase_timeout_in_secs` (CUBRIDQA-1743, #802) and `testcase_remove_passed_dump_yn`
(CUBRIDQA-1792, #822), both for CTP's own runner.

## 5. Which CTP each gate ran against

| Gate | CTP |
|---|---|
| sql and medium, ADR-017 | `a1bec876` (2026-08-20), `regression-sql.md` |
| isolation, ADR-018 | `a1bec87`, the same commit, `isolation-baseline.md` |
| shell, ADR-013 | **not recorded** before 2026-12-17. The runner's timeout handling followed the baseline's `TestMonitor`, which is older than #771. From 2026-12-17, `01c8d8f6` (develop), `shell-gate-ctp-develop.md` |

`a1bec876` already contains #771. The sql and isolation runners do not retry or monitor timeouts the
way shell does, so it does not change what those gates found. For shell, the next comparison has to
name the CTP it ran against, and with items 1 to 4 done it should be develop's. It was: the
comparison of 2026-12-17 ran against develop `01c8d8f6`, and testkit `395845f`: items 1 to 4 as
main has them, and 5 and 6 from PR #53, which was open then
([`shell-gate-ctp-develop.md`](shell-gate-ctp-develop.md)).
