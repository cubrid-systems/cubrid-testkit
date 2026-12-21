package shellsuite

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/cubrid-systems/cubrid-testkit/internal/conf"
	"github.com/cubrid-systems/cubrid-testkit/internal/dispatch"
	"github.com/cubrid-systems/cubrid-testkit/internal/exec"
	"github.com/cubrid-systems/cubrid-testkit/internal/feedback"
	"github.com/cubrid-systems/cubrid-testkit/internal/result"
)

func TestRunScriptRunsTheCaseFromItsOwnDirectory(t *testing.T) {
	c, err := Split("shell/_01_utility/backupdb/cases/backupdb.sh")
	if err != nil {
		t.Fatal(err)
	}
	got := RunScript(c, CaseOptions{Bits: "64", BigSpaceDir: "/big", BuildID: "11.4.0.1234"})

	for _, want := range []string{
		"cd shell/_01_utility/backupdb/cases",
		"ulimit -c unlimited",
		`if [ "$JAVA_HOME_64" ]; then`,
		"echo > backupdb.result",
		"sh backupdb.sh 2>&1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}

	// The result file must be truncated before the case runs, or a previous
	// attempt's verdict would be read as this one's.
	if strings.Index(got, "echo > backupdb.result") > strings.Index(got, "sh backupdb.sh") {
		t.Error("the result file is truncated after the case runs")
	}
}

func TestRunScriptLeavesOutWhatIsNotConfigured(t *testing.T) {
	c, _ := Split("a/b/cases/b.sh")
	got := RunScript(c, CaseOptions{})

	for _, unwanted := range []string{"JAVA_HOME_", "CUBRID_CHARSET", "EXCLUDED_CORES_BY_ASSERT_LINE"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unconfigured %s appeared in:\n%s", unwanted, got)
		}
	}
}

// The exported build id is spelled with three i's. Nothing in the case corpus
// reads it, but it is what cases have been able to see for years.
func TestTheBuildIDKeepsItsTypo(t *testing.T) {
	c, _ := Split("a/b/cases/b.sh")
	got := RunScript(c, CaseOptions{BuildID: "11.4"})
	if !strings.Contains(got, "export TEST_BUIILD_ID=11.4") {
		t.Errorf("TEST_BUIILD_ID was corrected; cases see the old spelling:\n%s", got)
	}
}

func TestAnEmptyHostAndUserBecomeShellExpansions(t *testing.T) {
	c, _ := Split("a/b/cases/b.sh")
	got := RunScript(c, CaseOptions{})
	for _, want := range []string{
		"export TEST_SSH_HOST=`hostname -i`",
		"export TEST_SSH_USER=`echo $USER`",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestVerdict(t *testing.T) {
	cases := []struct {
		name    string
		items   []string
		success bool
		core    bool
	}{
		{"a clean pass", []string{" : OK backupdb"}, true, false},
		{"nothing at all", nil, true, false},
		{"one NOK anywhere fails", []string{" : OK a", " : NOK b", " : OK c"}, false, false},
		{"a core", []string{" : NOK found core file /home/x/core.1"}, false, true},
		{"a fatal error", []string{" : NOK found fatal error"}, false, true},
		{"NOK in prose still fails", []string{"the answer was NOK for this case"}, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := verdictOf(c.items)
			if v.Success != c.success {
				t.Errorf("Success = %v, want %v", v.Success, c.success)
			}
			if v.HasCore != c.core {
				t.Errorf("HasCore = %v, want %v", v.HasCore, c.core)
			}
		})
	}
}

func TestABlankResultProducesBothOfCTPsLines(t *testing.T) {
	c, _ := Split("a/b/cases/b.sh")
	got := blankResultItems(c, time.Date(2026, 9, 2, 10, 0, 0, 0, time.UTC))

	if len(got) != 2 {
		t.Fatalf("got %d items, want 2", len(got))
	}
	if !strings.Contains(got[0], `a/b/cases\b.result`) {
		t.Errorf("the backslash in the first line is gone: %q", got[0])
	}
	if got[1] != " : NOK blank result" {
		t.Errorf("second line = %q", got[1])
	}
}

func TestResultItemFlagging(t *testing.T) {
	if got := resultItem("", "the case said this"); got != "the case said this" {
		t.Errorf("a case's own line was rewritten: %q", got)
	}
	if got := resultItem("NOK", "timeout"); got != " : NOK timeout" {
		t.Errorf("got %q", got)
	}
}

// ---------------------------------------------------------------------------
// A worker driving real cases.

// guardedChannel runs scripts locally, except the two that would take the
// machine down with them.
//
// KillScript kills every process the user owns whose name contains "cub", every
// JVM, every sleep, and -- when not local -- every shell script. Running it in a
// test would kill the test. RestoreScript deletes $CUBRID. Both are recorded and
// skipped, so the test can still assert that the worker asked for them.
type guardedChannel struct {
	inner *exec.Local

	// version is what the build-identity probe answers. A test machine has no
	// CUBRID on it, and refusing to run without one is the runner behaving
	// correctly, so the answer is supplied rather than the check removed.
	version string

	// blankSweeps is how many sweeps answer with nothing, which the monitor
	// takes for a cleanup that failed.
	blankSweeps int

	// killCases lets KillCaseScript run, so a timed-out case really ends.
	killCases bool

	mu  sync.Mutex
	ran []string
}

func (g *guardedChannel) Run(ctx context.Context, script string) (exec.Result, error) {
	g.mu.Lock()
	g.ran = append(g.ran, script)
	g.mu.Unlock()

	switch {
	case strings.Contains(script, "cubrid_rel"): // versionScript, and the report's own probe
		v := g.version
		if v == "" {
			v = "CUBRID 11.4.5 (11.4.5.1875-74d17e9) (64bit release build for Linux) (Apr 29 2026 15:30:55)"
		}
		return exec.Result{Stdout: v}, nil
	case strings.Contains(script, "KILL TESTCASE TREE") && !g.killCases:
		return exec.Result{Stdout: "KILL TESTCASE TREE (b.sh): (skipped by the test)\n"}, nil
	case strings.Contains(script, "cubrid service stop"):
		g.mu.Lock()
		blank := g.blankSweeps > 0
		if blank {
			g.blankSweeps--
		}
		g.mu.Unlock()
		if blank {
			return exec.Result{}, nil
		}
		return exec.Result{Stdout: "(kill skipped by the test)"}, nil
	case strings.Contains(script, ".CUBRID_SHELL_FM"):
		return exec.Result{Stdout: "(restore skipped by the test)"}, nil
	case strings.Contains(script, "do_check_more_errors"):
		return exec.Result{}, nil
	}
	return g.inner.Run(ctx, script)
}

func (g *guardedChannel) Put(ctx context.Context, l, r string) error { return g.inner.Put(ctx, l, r) }
func (g *guardedChannel) Get(ctx context.Context, r, l string) error { return g.inner.Get(ctx, r, l) }
func (g *guardedChannel) Describe() string                           { return "test" }
func (g *guardedChannel) Close() error                               { return nil }

func (g *guardedChannel) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.ran)
}

// times counts the scripts that contained substr, and where gives the index of
// the first, or -1.
func (g *guardedChannel) times(substr string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, s := range g.ran {
		if strings.Contains(s, substr) {
			n++
		}
	}
	return n
}

func (g *guardedChannel) where(substr string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, s := range g.ran {
		if strings.Contains(s, substr) {
			return i
		}
	}
	return -1
}

func (g *guardedChannel) asked(substr string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, s := range g.ran {
		if strings.Contains(s, substr) {
			return true
		}
	}
	return false
}

// writeCase creates <root>/<name>/cases/<name>.sh containing body.
func writeCase(t *testing.T, root, name, body string) string {
	t.Helper()
	dir := filepath.Join(root, name, "cases")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+".sh")
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// recordingFeedback keeps the case events so a test can read what feedback was
// told, which is not always what the worker log says.
type recordingFeedback struct {
	feedback.Null
	stopped []feedback.CaseStop
}

func (r *recordingFeedback) CaseStop(ev feedback.CaseStop) { r.stopped = append(r.stopped, ev) }

func (r *recordingFeedback) find(name string) *feedback.CaseStop {
	for i := range r.stopped {
		if r.stopped[i].Case == name {
			return &r.stopped[i]
		}
	}
	return nil
}

func newSink(t *testing.T) *result.Sink {
	t.Helper()
	s, err := result.Open(&conf.Home{Path: t.TempDir()}, "shell", false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestAWorkerRunsCasesAndRecordsTheirVerdicts(t *testing.T) {
	root := t.TempDir()
	pass := writeCase(t, root, "passing", `echo " : OK passing" >> passing.result`)
	fail := writeCase(t, root, "failing", `echo CONSOLE-MARKER; echo " : NOK it did not work" >> failing.result`)

	ch := &guardedChannel{inner: exec.NewLocal("")}
	sink := newSink(t)
	q := dispatch.New([]string{pass, fail}, 0)

	reported := &recordingFeedback{}
	w := &Worker{
		EnvID: "env1", Channel: ch, Queue: q, Sink: sink,
		Report: reported, Local: true,
	}
	if err := w.Run(t.Context()); err != nil {
		t.Fatal(err)
	}

	fin, err := os.ReadFile(filepath.Join(sink.Dir(), "dispatch_tc_FIN_env1.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{pass, fail} {
		if !strings.Contains(string(fin), want) {
			t.Errorf("%s is missing from the finished list:\n%s", want, fin)
		}
	}

	log, err := os.ReadFile(filepath.Join(sink.Dir(), "test_env1.log"))
	if err != nil {
		t.Fatal(err)
	}
	// The result file is "\n : OK passing\n" -- the run script empties it with
	// `echo >` first -- and CTP reads it with cat through SSHConnect.execute, which
	// trims: the first item loses the space before it (Test.java, ctpOutput).
	if !hasLine(string(log), ": OK passing") {
		t.Errorf("the passing case's result is not in the worker log:\n%s", log)
	}

	// The console output belongs to feedback, and to the worker log only once --
	// as the case produced it. CTP wrote the items to workerLog and the banner
	// plus the console to resultCont, and the two never met.
	if n := strings.Count(string(log), "CONSOLE-MARKER"); n != 1 {
		t.Errorf("the failing case's console output is in the worker log %d times, want 1:\n%s", n, log)
	}
	if strings.Contains(string(log), consoleBanner) {
		t.Error("the console banner reached the worker log; CTP put it in resultCont only")
	}
	failed := reported.find(fail)
	if failed == nil {
		t.Fatal("feedback never heard about the failing case")
	}
	if !strings.Contains(failed.ResultText, consoleBanner) ||
		!strings.Contains(failed.ResultText, "CONSOLE-MARKER") {
		t.Errorf("feedback did not get the banner and the console output:\n%s", failed.ResultText)
	}

	if !ch.asked("cubrid service stop") {
		t.Error("the worker never asked for a process reset")
	}
	if !ch.asked(".CUBRID_SHELL_FM") {
		t.Error("the worker never asked to restore CUBRID")
	}
}

// A case that writes nothing is not a pass. CTP re-read the file six times a
// second apart before deciding, which is a real wait; the test shortens nothing
// and instead checks the two items it produces.
func TestACaseThatWritesNoResultFails(t *testing.T) {
	root := t.TempDir()
	silent := writeCase(t, root, "silent", `true`)

	ch := &guardedChannel{inner: exec.NewLocal("")}
	sink := newSink(t)
	q := dispatch.New([]string{silent}, 0)

	w := &Worker{EnvID: "env1", Channel: ch, Queue: q, Sink: sink, Report: feedback.Null{}, Local: true}
	if err := w.Run(t.Context()); err != nil {
		t.Fatal(err)
	}

	log, err := os.ReadFile(filepath.Join(sink.Dir(), "test_env1.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "blank result") {
		t.Errorf("a silent case was not recorded as blank:\n%s", log)
	}
}

// A case is judged by what it wrote, not by how it exited -- CTP never read the
// status, and most of the corpus ends on whatever its last command returned.
func TestACaseThatExitsNonZeroKeepsItsVerdict(t *testing.T) {
	root := t.TempDir()
	exits := writeCase(t, root, "exits", `echo " : OK exits" >> exits.result; exit 7`)

	ch := &guardedChannel{inner: exec.NewLocal("")}
	sink := newSink(t)
	reported := &recordingFeedback{}
	w := &Worker{EnvID: "env1", Channel: ch, Queue: dispatch.New([]string{exits}, 0), Sink: sink,
		Report: reported, Local: true}
	if err := w.Run(t.Context()); err != nil {
		t.Fatal(err)
	}

	got := reported.find(exits)
	if got == nil {
		t.Fatal("feedback never heard about the case")
	}
	if !got.Success || strings.Contains(got.ResultText, "Runtime error") {
		t.Errorf("a case that wrote OK and exited 7 was judged by its status:\n%s", got.ResultText)
	}
}

// A result file that is not there is an empty answer, not a failure to read one.
// cat exits 1 on it; taken as an error, the case would be a runtime error rather
// than the blank result CTP reports for it.
func TestACaseThatRemovesItsResultIsBlankNotARuntimeError(t *testing.T) {
	root := t.TempDir()
	gone := writeCase(t, root, "gone", `rm -f gone.result`)

	ch := &guardedChannel{inner: exec.NewLocal("")}
	sink := newSink(t)
	w := &Worker{EnvID: "env1", Channel: ch, Queue: dispatch.New([]string{gone}, 0), Sink: sink,
		Report: feedback.Null{}, Local: true}
	if err := w.Run(t.Context()); err != nil {
		t.Fatal(err)
	}

	log, err := os.ReadFile(filepath.Join(sink.Dir(), "test_env1.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "blank result") || strings.Contains(string(log), "Runtime error") {
		t.Errorf("a missing result file was not recorded as blank:\n%s", log)
	}
}

// A retried case has produced no verdict yet: it must not be printed and must not
// be written to the finished list, or resuming would skip a case that never
// passed.
func TestARetriedCaseIsNotYetRecordedAsFinished(t *testing.T) {
	root := t.TempDir()
	flaky := writeCase(t, root, "flaky", strings.Join([]string{
		`n=$(cat /tmp/none 2>/dev/null || cat .attempts 2>/dev/null || echo 0)`,
		`n=$((n+1)); echo $n > .attempts`,
		`if [ "$n" -ge 2 ]; then echo " : OK flaky" >> flaky.result;`,
		`else echo " : NOK not yet" >> flaky.result; fi`,
	}, "\n"))

	ch := &guardedChannel{inner: exec.NewLocal("")}
	sink := newSink(t)
	q := dispatch.New([]string{flaky}, 1)

	w := &Worker{EnvID: "env1", Channel: ch, Queue: q, Sink: sink, Report: feedback.Null{}, Local: true}
	if err := w.Run(t.Context()); err != nil {
		t.Fatal(err)
	}

	fin, err := os.ReadFile(filepath.Join(sink.Dir(), "dispatch_tc_FIN_env1.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(fin), flaky); got != 1 {
		t.Errorf("the case appears %d times in the finished list, want 1:\n%s", got, fin)
	}

	log, err := os.ReadFile(filepath.Join(sink.Dir(), "test_env1.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !hasLine(string(log), ": NOK not yet") {
		t.Errorf("the first attempt is missing, so nothing was retried:\n%s", log)
	}
	if !hasLine(string(log), ": OK flaky") {
		t.Errorf("the retry is missing:\n%s", log)
	}
}

// A case that timed out is not tried again, however many retries the
// configuration allows (CUBRIDQA-1402). This one would pass on a second attempt,
// so a retry would turn its timeout into a pass.
func TestATimedOutCaseIsNotRetried(t *testing.T) {
	root := t.TempDir()
	hangs := writeCase(t, root, "hangs", strings.Join([]string{
		`n=$(cat .attempts 2>/dev/null || echo 0)`,
		`n=$((n+1)); echo $n > .attempts`,
		`if [ "$n" -ge 2 ]; then echo " : OK second attempt" >> hangs.result; exit 0; fi`,
		`echo " : NOK first attempt" >> hangs.result`,
		`sleep 60 & echo $! > child.pid; wait`,
	}, "\n"))

	ch := &guardedChannel{inner: exec.NewLocal(""), killCases: true}
	sink := newSink(t)
	w := &Worker{EnvID: "env1", Channel: ch, Queue: dispatch.New([]string{hangs}, 1), Sink: sink,
		Report: feedback.Null{}, Local: true, MaxRetry: 1}
	m := &Monitor{Worker: w, Channel: ch, Timeout: 200 * time.Millisecond, Local: true, EscalateAfter: -1}

	done := make(chan error, 1)
	go func() { done <- w.Run(t.Context()) }()
	deadline := time.After(30 * time.Second)
	for running := true; running; {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			running = false
		case <-deadline:
			t.Fatal("the worker did not finish: the timed-out case was never ended")
		case <-time.After(100 * time.Millisecond):
			m.check(t.Context())
		}
	}

	attempts, err := os.ReadFile(filepath.Join(filepath.Dir(hangs), ".attempts"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(attempts)); got != "1" {
		t.Errorf("the case ran %s times, want once", got)
	}
	// What the case started goes with it, or it outlives the run.
	if pid := readPID(t, filepath.Join(filepath.Dir(hangs), "child.pid")); alive(pid) {
		t.Errorf("the case's child %d outlived the case", pid)
		syscall.Kill(pid, syscall.SIGKILL)
	}
	log, err := os.ReadFile(filepath.Join(sink.Dir(), "test_env1.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "NOK timeout") {
		t.Errorf("the case is not recorded as a timeout:\n%s", log)
	}
}

func TestAMonitorIsInertWithoutATimeout(t *testing.T) {
	ch := &guardedChannel{inner: exec.NewLocal("")}
	m := &Monitor{Worker: &Worker{}, Channel: ch, Timeout: 0}

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	m.Watch(ctx) // returns immediately rather than polling until the deadline

	if n := ch.count(); n != 0 {
		t.Errorf("a disabled monitor still ran %d scripts", n)
	}
}

// The monitor does not cancel the case. Cancelling closes the channel and leaves
// the case's processes running on the far machine; killing them makes the case's
// own command return, which is the only way the next case starts clean.
func TestTheMonitorKillsTheProcessesRatherThanTheConnection(t *testing.T) {
	ch := &guardedChannel{inner: exec.NewLocal("")}
	w := &Worker{EnvID: "env1", Channel: ch, Sink: newSink(t), Report: feedback.Null{}, Local: true}
	w.beginCase(time.Now().Add(-time.Hour), timedCase, func() {})

	m := &Monitor{Worker: w, Channel: ch, Timeout: time.Second, Local: true, EscalateAfter: -1}
	m.check(t.Context())

	if !ch.asked("cubrid service stop") {
		t.Error("the monitor did not kill anything")
	}
	if !w.tookTooLong() {
		t.Error("the case was not marked as timed out")
	}
}

// timedCase is the case the monitor tests time out.
var timedCase = Case{Path: "a/b/cases/b.sh", Dir: "a/b/cases", Script: "b.sh"}

// monitorReports counts what the monitor reports to feedback.
type monitorReports struct {
	feedback.Null
	mu      sync.Mutex
	actions []string
}

func (r *monitorReports) CaseMonitor(name, action, envID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.actions = append(r.actions, action)
}

func (r *monitorReports) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.actions)
}

func monitorLog(t *testing.T, w *Worker) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(w.Sink.Dir(), "monitor_"+w.EnvID+".log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// CTP resolves a timeout once since CUBRIDQA-1402: one sweep and one feedback
// entry, however long the case goes on running. Before that it swept and
// reported every three seconds, and so did this.
func TestTheMonitorResolvesATimeoutOnce(t *testing.T) {
	ch := &guardedChannel{inner: exec.NewLocal("")}
	report := &monitorReports{}
	w := &Worker{EnvID: "env1", Channel: ch, Sink: newSink(t), Report: report, Local: true}
	w.beginCase(time.Now().Add(-time.Hour), timedCase, func() {})

	m := &Monitor{Worker: w, Channel: ch, Timeout: time.Second, Local: true, EscalateAfter: -1}
	for range 3 {
		m.check(t.Context())
	}

	if n := ch.times("cubrid service stop"); n != 1 {
		t.Errorf("the sweep ran %d times, want once", n)
	}
	if n := ch.times("KILL TESTCASE TREE"); n != 1 {
		t.Errorf("the case was killed %d times, want once", n)
	}
	if n := report.count(); n != 1 {
		t.Errorf("feedback got %d timeout entries, want one", n)
	}
	log := monitorLog(t, w)
	if n := strings.Count(log, "timeout detected"); n != 1 {
		t.Errorf("the monitor log says %d times that the timeout was detected, want once:\n%s", n, log)
	}
	if !strings.Contains(log, "[RESOLVE] KILL TESTCASE TREE (b.sh):") {
		t.Errorf("the monitor log does not record the kill:\n%s", log)
	}
}

// A sweep that failed has not cleaned anything, so the next pass tries again --
// and reports nothing until one has worked.
func TestAFailedCleanupIsRetriedOnTheNextPass(t *testing.T) {
	ch := &guardedChannel{inner: exec.NewLocal(""), blankSweeps: 1}
	report := &monitorReports{}
	w := &Worker{EnvID: "env1", Channel: ch, Sink: newSink(t), Report: report, Local: true}
	w.beginCase(time.Now().Add(-time.Hour), timedCase, func() {})

	m := &Monitor{Worker: w, Channel: ch, Timeout: time.Second, Local: true, EscalateAfter: -1}
	m.check(t.Context())
	if n := report.count(); n != 0 {
		t.Errorf("a failed cleanup was reported as a resolved timeout")
	}
	if log := monitorLog(t, w); !strings.Contains(log, "process cleanup failed, will retry next cycle") {
		t.Errorf("the failure is not in the monitor log:\n%s", log)
	}

	m.check(t.Context())
	m.check(t.Context())
	if n := ch.times("cubrid service stop"); n != 2 {
		t.Errorf("the sweep ran %d times, want twice: once failed, once not", n)
	}
	if n := report.count(); n != 1 {
		t.Errorf("feedback got %d timeout entries, want one", n)
	}
}

// The case goes before the services, or it starts again what the sweep stops.
func TestTheCaseIsKilledBeforeTheSweep(t *testing.T) {
	ch := &guardedChannel{inner: exec.NewLocal("")}
	w := &Worker{EnvID: "env1", Channel: ch, Sink: newSink(t), Report: feedback.Null{}, Local: true}
	w.beginCase(time.Now().Add(-time.Hour), timedCase, func() {})

	(&Monitor{Worker: w, Channel: ch, Timeout: time.Second, Local: true, EscalateAfter: -1}).check(t.Context())

	kill, sweep := ch.where("KILL TESTCASE TREE"), ch.where("cubrid service stop")
	if kill < 0 || sweep < 0 || kill > sweep {
		t.Errorf("want the case killed before the sweep; the kill was script %d and the sweep %d", kill, sweep)
	}
}

// A cleanup that finishes after the worker has moved on belongs to the case
// that is over. Marking the next one would skip its cleanup if it timed out.
func TestALateCleanupDoesNotMarkTheNextCase(t *testing.T) {
	w := &Worker{}
	first := time.Now().Add(-time.Hour)
	w.beginCase(first, timedCase, func() {})
	w.timeOut(first)

	next := time.Now()
	w.beginCase(next, timedCase, func() {})
	w.timeOut(next)
	w.markCleanedUp(first)
	if _, cleaned, _ := w.timeOut(next); cleaned {
		t.Error("the next case was marked cleaned up by the previous case's cleanup")
	}
}

// The monitor reads the start time, then marks the timeout. If the case ended
// in between, the mark would land on the next case: it would fail with a
// timeout it never had, and lose its retry for it.
func TestATimeoutReadForAnEndedCaseMarksNothing(t *testing.T) {
	w := &Worker{}
	first := time.Now().Add(-time.Hour)
	w.beginCase(first, timedCase, func() {})
	w.endCase()
	w.beginCase(time.Now(), timedCase, func() {})

	if _, _, ok := w.timeOut(first); ok {
		t.Error("a timeout read for the case that ended was applied")
	}
	if w.tookTooLong() {
		t.Error("the case now running was marked as timed out")
	}
}

// Escalation is for the case a cleanup cannot free, and that includes the one
// whose cleanup keeps failing. It must not wait for a cleanup to succeed.
func TestAFailingCleanupStillEscalates(t *testing.T) {
	ch := &guardedChannel{inner: exec.NewLocal(""), blankSweeps: 100}
	w := &Worker{EnvID: "env1", Channel: ch, Sink: newSink(t), Report: feedback.Null{}, Local: true}

	aborted := false
	w.beginCase(time.Now().Add(-time.Hour), timedCase, func() { aborted = true })

	m := &Monitor{Worker: w, Channel: ch, Timeout: time.Second, Local: true, EscalateAfter: time.Nanosecond}
	m.check(t.Context())
	if aborted {
		t.Error("the monitor gave up on the first pass")
	}
	m.check(t.Context())
	if !aborted {
		t.Error("a case whose cleanup kept failing was never ended")
	}
}

// A sweep that does not free the case used to leave the worker blocked for good.
// docs/project/evidence/regression-shell.md records the run where that happened.
func TestTheMonitorEndsACaseTheSweepDidNotFree(t *testing.T) {
	ch := &guardedChannel{inner: exec.NewLocal("")}
	w := &Worker{EnvID: "env1", Channel: ch, Sink: newSink(t), Report: feedback.Null{}, Local: true}

	aborted := false
	w.beginCase(time.Now().Add(-time.Hour), timedCase, func() { aborted = true })

	m := &Monitor{Worker: w, Channel: ch, Timeout: time.Second, Local: true, EscalateAfter: time.Nanosecond}
	m.check(t.Context()) // resolves, and starts the grace period
	if aborted {
		t.Error("the monitor gave up on the first pass, before the sweep had a chance")
	}
	m.check(t.Context()) // the grace period has passed; the case is still running
	if !aborted {
		t.Error("the case was never ended, so the worker would wait for it for ever")
	}
}

// Off means off: a run that wants CTP's behaviour unaltered gets it.
func TestEscalationCanBeTurnedOff(t *testing.T) {
	ch := &guardedChannel{inner: exec.NewLocal("")}
	w := &Worker{EnvID: "env1", Channel: ch, Sink: newSink(t), Report: feedback.Null{}, Local: true}

	aborted := false
	w.beginCase(time.Now().Add(-time.Hour), timedCase, func() { aborted = true })

	m := &Monitor{Worker: w, Channel: ch, Timeout: time.Second, Local: true, EscalateAfter: -1}
	m.check(t.Context())
	m.check(t.Context())
	if aborted {
		t.Error("escalation ran with a negative grace period")
	}
}

// hasLine reports whether text has want as a whole line.
func hasLine(text, want string) bool {
	for _, l := range strings.Split(text, "\n") {
		if l == want {
			return true
		}
	}
	return false
}
