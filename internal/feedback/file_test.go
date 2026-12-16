package feedback

import (
	"bytes"
	"encoding/xml"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func open(t *testing.T, continueMode bool) (*File, string, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	out := &bytes.Buffer{}
	f, err := Open(dir, "shell", out, continueMode, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f, dir, out
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func pass(name string) CaseStop {
	return CaseStop{Case: name, EnvID: "EnvId=env1[host]", Success: true, Elapsed: 1500 * time.Millisecond}
}

func fail(name string, retry int) CaseStop {
	return CaseStop{
		Case: name, EnvID: "EnvId=env1[host]", Success: false,
		Elapsed: 2 * time.Second, ResultText: " : NOK it did not work", RetryCount: retry,
	}
}

func TestTheSummaryIsWhatAnyoneActuallyReads(t *testing.T) {
	f, _, out := open(t, false)

	f.TaskStart("")
	f.TotalTestCase(3, 1, 0)
	f.CaseStop(pass("shell/a/cases/a.sh"))
	f.CaseStop(fail("shell/b/cases/b.sh", 0))
	f.CaseStop(CaseStop{Case: "shell/c/cases/c.sh", SkipType: SkipTypeByMacro, Elapsed: -1})
	f.TaskStop()

	got := out.String()
	for _, want := range []string{
		"Test Category:shell",
		"The Number of Test Cases: 3 (macro skipped: 1, bug skipped: 0)",
		"============= PRINT SUMMARY ==================",
		"Total Case:3",
		"Total Execution Case:2",
		"Total Success Case:1",
		"Total Fail Case:1",
		"Total Skip Case:1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// The feedback log spells the retry flag as a label, "[NOK]: TRY-> = 2", while
// the console spells it as a prefix, "[NOK], TRY->2". Two spellings of the same
// thing, both frozen, and only one of them is where anyone looks.
func TestTheFeedbackLogSpellsTheRetryFlagItsOwnWay(t *testing.T) {
	f, dir, _ := open(t, false)
	f.TaskStart("")
	f.CaseStop(fail("shell/b/cases/b.sh", 2))
	f.Close()

	log := read(t, dir, "feedback.log")
	if !strings.Contains(log, "[NOK]: TRY-> = 2 shell/b/cases/b.sh 2000 EnvId=env1[host]") {
		t.Errorf("the failing line is not what CTP wrote:\n%s", log)
	}
}

func TestAPassingCaseLineCarriesItsElapsedMilliseconds(t *testing.T) {
	f, dir, _ := open(t, false)
	f.TaskStart("")
	f.CaseStop(pass("shell/a/cases/a.sh"))
	f.Close()

	if want := "[OK]:  shell/a/cases/a.sh 1500 EnvId=env1[host]"; !strings.Contains(read(t, dir, "feedback.log"), want) {
		t.Errorf("missing %q in:\n%s", want, read(t, dir, "feedback.log"))
	}
}

// A retry is not a verdict. It appears in the log so a reader can see the case
// was tried, and it must not move a counter or the run's totals stop adding up.
func TestARetryMovesNoCounter(t *testing.T) {
	f, _, _ := open(t, false)
	f.TaskStart("")
	f.TotalTestCase(1, 0, 0)
	f.CaseStopRetry(fail("shell/b/cases/b.sh", 1))

	if s := f.Stats(); s.Fail != 0 || s.Executed != 0 {
		t.Errorf("a retry moved the counters: %+v", s)
	}
	f.CaseStop(pass("shell/b/cases/b.sh"))
	if s := f.Stats(); s.Success != 1 || s.Fail != 0 {
		t.Errorf("the eventual pass was not counted alone: %+v", s)
	}
}

func TestTheCountersAreReadableAsProperties(t *testing.T) {
	f, dir, _ := open(t, false)
	f.TaskStart("")
	f.TotalTestCase(2, 0, 0)
	f.CaseStop(pass("shell/a/cases/a.sh"))

	data := read(t, dir, statusFile)
	for _, want := range []string{
		"total_case_count=1",
		"total_executed_case_count=1",
		"total_success_case_count=1",
		"total_fail_case_count=0",
		"total_skip_case_count=0",
	} {
		if !strings.Contains(data, want) {
			t.Errorf("missing %q in:\n%s", want, data)
		}
	}
}

// CTP wrote this file with Properties.store, which stamps the current time into a
// comment and emits keys in hash order -- so it differed on every run for reasons
// that had nothing to do with the run.
func TestTheCountersFileIsTheSameTwice(t *testing.T) {
	write := func() string {
		f, dir, _ := open(t, false)
		f.TaskStart("")
		f.TotalTestCase(1, 0, 0)
		f.CaseStop(pass("shell/a/cases/a.sh"))
		f.Close()
		return read(t, dir, statusFile)
	}
	if first, second := write(), write(); first != second {
		t.Errorf("two identical runs produced different counters:\n%q\nvs\n%q", first, second)
	}
}

func TestAResumedRunPicksTheCountersUp(t *testing.T) {
	dir := t.TempDir()

	first, err := Open(dir, "shell", nil, false, "")
	if err != nil {
		t.Fatal(err)
	}
	first.TaskStart("")
	first.TotalTestCase(2, 0, 0)
	first.CaseStop(pass("shell/a/cases/a.sh"))
	first.Close()

	second, err := Open(dir, "shell", nil, true, "")
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if got := second.Stats().Success; got != 1 {
		t.Fatalf("the resumed run starts at %d successes, want 1", got)
	}

	second.TaskContinue()
	second.CaseStop(pass("shell/b/cases/b.sh"))
	if got := second.Stats().Success; got != 2 {
		t.Errorf("after the resumed run: %d successes, want 2", got)
	}
}

// setTotalTestCase returns early on a resumed run, so the two counts are absent
// from a resumed run's console. That is CTP's behaviour and it is why a resumed
// run looks like it started in the middle.
func TestAResumedRunDoesNotReprintTheCounts(t *testing.T) {
	f, _, out := open(t, true)
	f.TotalTestCase(5, 0, 0)
	if strings.Contains(out.String(), "The Number of Test Cases") {
		t.Errorf("a resumed run reprinted the counts:\n%s", out.String())
	}
}

// ---------------------------------------------------------------------------
// The XML report.

func TestTheReportIsWellFormedJUnit(t *testing.T) {
	f, dir, _ := open(t, false)
	f.TaskStart("")
	f.TotalTestCase(3, 1, 0)
	f.CaseStop(pass("shell/a/cases/a.sh"))
	f.CaseStop(fail("shell/b/cases/b.sh", 0))
	f.CaseStop(CaseStop{Case: "shell/c/cases/c.sh", SkipType: SkipTypeByMacro})
	f.TaskStop()
	f.Close()

	body := read(t, dir, "linux_shell.xml")

	var suites struct {
		Suites []struct {
			Name  string `xml:"name,attr"`
			Tests string `xml:"tests,attr"`
			Cases []struct {
				Classname string `xml:"classname,attr"`
				Name      string `xml:"name,attr"`
				File      string `xml:"file,attr"`
				Failure   *struct {
					Message string `xml:"message,attr"`
					Type    string `xml:"type,attr"`
					Text    string `xml:",chardata"`
				} `xml:"failure"`
				Skipped *struct {
					Message string `xml:"message,attr"`
				} `xml:"skipped"`
			} `xml:"testcase"`
		} `xml:"testsuite"`
	}
	if err := xml.Unmarshal([]byte(body), &suites); err != nil {
		t.Fatalf("the report is not parseable XML: %v\n%s", err, body)
	}
	if len(suites.Suites) != 1 {
		t.Fatalf("got %d suites, want 1:\n%s", len(suites.Suites), body)
	}
	s := suites.Suites[0]
	if s.Name != "shell" {
		t.Errorf("suite name = %q", s.Name)
	}
	if len(s.Cases) != 3 {
		t.Fatalf("got %d cases, want 3:\n%s", len(s.Cases), body)
	}
	if s.Cases[1].Failure == nil || s.Cases[1].Failure.Type != "TestFailure" {
		t.Errorf("the failing case has no failure element:\n%s", body)
	}
	if !strings.Contains(s.Cases[1].Failure.Text, "it did not work") {
		t.Errorf("the failure detail is missing:\n%s", body)
	}
	if s.Cases[2].Skipped == nil {
		t.Errorf("the skipped case has no skipped element:\n%s", body)
	}
	// The case's directory, since #798; it was a GitHub link.
	if want := "shell/a/cases"; s.Cases[0].Classname != want {
		t.Errorf("classname = %q, want %q", s.Cases[0].Classname, want)
	}
}

// The report is named after the tested build once it is finished (#797), and
// says which build that was.
func TestTheReportIsNamedAfterTheTestedBuild(t *testing.T) {
	f, dir, _ := open(t, false)
	f.SetBuild(Build{ID: "11.5.0.3297-ce34603", Bits: "64bits", Branch: "develop",
		Rel: "CUBRID 11.5.0 (11.5.0.3297-ce34603) (64bit optdebug build for Linux) (Dec 15 2026)"})
	f.TaskStart("")
	f.TotalTestCase(1, 0, 0)
	f.CaseStop(pass("shell/a/cases/a.sh"))
	f.TaskStop()
	f.Close()

	if _, err := os.Stat(filepath.Join(dir, "linux_shell.xml")); !os.IsNotExist(err) {
		t.Errorf("the report kept the name it opened with: %v", err)
	}
	body := read(t, dir, "linux_shell_64bit_optdebug.xml")
	for _, want := range []string{
		`<property name="ctp_version" value="0.9.2.003"/>`,
		`<property name="cubrid_build" value="11.5.0.3297-ce34603"/>`,
		`<property name="bits" value="64bits"/>`,
		`<property name="testcase_branch" value="develop"/>`,
		`<testsuites tests="1" failures="0" errors="0" skipped="0" time="`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the report has no %s:\n%s", want, body)
		}
	}
}

// The report is finished when the task stops, not when the backend is closed:
// the run directory is packed in between, and the archive must hold the
// report complete and under its final name.
func TestTheReportIsFinishedWhenTheTaskStops(t *testing.T) {
	f, dir, _ := open(t, false)
	f.SetBuild(Build{Rel: "CUBRID 11.5.0 (11.5.0.1-abc) (64bit release build for Linux) (x)"})
	f.TaskStart("")
	f.TotalTestCase(1, 0, 0)
	f.CaseStop(pass("shell/a/cases/a.sh"))
	f.TaskStop() // and no Close yet

	body := read(t, dir, "linux_shell_64bit_release.xml")
	if !strings.HasSuffix(body, "</testsuites>") || !strings.Contains(body, `<testsuites tests="1"`) {
		t.Errorf("the report is not finished at task stop:\n%s", body)
	}
}

// A timeout and a core are errors, of their own types; anything else that
// failed is a failure.
func TestAFailureSaysWhatKindItWas(t *testing.T) {
	f, dir, _ := open(t, false)
	f.TaskStart("")
	f.TotalTestCase(3, 0, 0)
	hung := fail("shell/a/cases/hung.sh", 0)
	hung.TimedOut = true
	core := fail("shell/a/cases/core.sh", 0)
	core.HasCore, core.TimedOut = true, true
	f.CaseStop(hung)
	f.CaseStop(core)
	f.CaseStop(fail("shell/a/cases/nok.sh", 0))
	f.Close()

	body := read(t, dir, "linux_shell.xml")
	for _, want := range []string{
		`<error message="timeout" type="Timeout">`,
		`<error message="core file or fatal error found" type="CoreDump">`,
		`<failure message="Test failed" type="TestFailure">`,
		`failures="1" errors="2"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the report has no %s:\n%s", want, body)
		}
	}
}

// A retried case is one testcase: the try that decided it, with the earlier
// failed tries inside it in try order -- flaky when it passed in the end, rerun
// when it did not. It is written only once all its tries are in, whichever
// order they arrive in.
func TestARetriedCaseKeepsItsEarlierTries(t *testing.T) {
	f, dir, _ := open(t, false)
	f.TaskStart("")
	f.TotalTestCase(2, 0, 0)

	f.CaseStopRetry(fail("shell/a/cases/flaky.sh", 0))
	f.CaseStopRetry(fail("shell/a/cases/flaky.sh", 1))
	final := pass("shell/a/cases/flaky.sh")
	final.RetryCount = 2
	f.CaseStop(final)

	// The last try of this one reports before its first.
	f.CaseStop(fail("shell/a/cases/broken.sh", 1))
	if body := read(t, dir, "linux_shell.xml"); strings.Contains(body, "broken.sh") {
		t.Errorf("a case was written before its earlier try arrived:\n%s", body)
	}
	f.CaseStopRetry(fail("shell/a/cases/broken.sh", 0))
	f.Close()

	body := read(t, dir, "linux_shell.xml")
	if n := strings.Count(body, "<testcase "); n != 2 {
		t.Errorf("got %d testcases, want 2:\n%s", n, body)
	}
	if n := strings.Count(body, "<flakyFailure "); n != 2 {
		t.Errorf("got %d flakyFailure, want 2:\n%s", n, body)
	}
	if !strings.Contains(body, "<rerunFailure ") {
		t.Errorf("the failed case has no rerunFailure:\n%s", body)
	}
	if !strings.Contains(body, `tests="2" failures="1" errors="0"`) {
		t.Errorf("the counts are not two cases, one failed:\n%s", body)
	}
}

// CTP's resumed runs used to produce a broken report: writeTestSuiteStart was
// reached only from setTotalTestCase, which returns early in continue mode, so
// no <testsuite> was ever opened. Since #798 CTP opens the report when the task
// continues, and so does this.
func TestAResumedRunStillProducesAParseableReport(t *testing.T) {
	f, dir, _ := open(t, true)
	f.TaskContinue()
	f.TotalTestCase(5, 0, 0) // returns early, as CTP's did
	f.CaseStop(pass("shell/a/cases/a.sh"))
	f.TaskStop()
	f.Close()

	body := read(t, dir, "linux_shell.xml")
	var v any
	if err := xml.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("a resumed run's report does not parse: %v\n%s", err, body)
	}
	if !strings.Contains(body, "<testsuite ") {
		t.Errorf("the case was written outside any suite:\n%s", body)
	}
}

func TestCaseOutputCannotBreakOutOfTheCDATASection(t *testing.T) {
	f, dir, _ := open(t, false)
	f.TaskStart("")
	f.TotalTestCase(1, 0, 0)
	f.CaseStop(CaseStop{
		Case: "shell/x/cases/x.sh", Success: false,
		ResultText: `a case printed ]]> and then <injected/> & "quotes"`,
	})
	f.Close()

	body := read(t, dir, "linux_shell.xml")
	var v any
	if err := xml.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("hostile case output broke the report: %v\n%s", err, body)
	}
}

func TestAnUnknownPathKeepsItsFullName(t *testing.T) {
	if got := caseRelative("/somewhere/else/x.sh", "shell"); got != "/somewhere/else/x.sh" {
		t.Errorf("got %q", got)
	}
	if got := caseRelative("/home/qa/cubrid-testcases-private-ex/shell/a/cases/a.sh", "shell"); got != "shell/a/cases/a.sh" {
		t.Errorf("got %q", got)
	}
}

func TestConsoleWritesNoFiles(t *testing.T) {
	out := &bytes.Buffer{}
	f := Console("unittest", out)
	f.TaskStart("")
	f.TotalTestCase(2, 0, 0)
	f.CaseStop(pass("a"))
	f.TaskStop()

	if !strings.Contains(out.String(), "Test Category:unittest") {
		t.Errorf("the console lines are missing:\n%s", out.String())
	}
}

// The whole report a run produces, byte for byte, with only the suite's time
// and timestamp masked. Every try carries its own text, so which try became
// the case, the order of the earlier ones, the property order and each
// element's message and type are all visible.
func TestARunsWholeReport(t *testing.T) {
	t.Setenv("HOSTNAME", "h1")
	f, dir, _ := open(t, false)
	f.SetBuild(Build{ID: "11.5.0.1-abc", Bits: "64bits", Branch: "develop"})
	f.TaskStart("")
	f.TotalTestCase(6, 1, 1)

	try := func(name string, retry int, text string) CaseStop {
		return CaseStop{Case: "/r/shell/a/cases/" + name, EnvID: "EnvId=env1[host]",
			Elapsed: 2 * time.Second, ResultText: text, RetryCount: retry}
	}
	f.CaseStop(pass("/r/shell/a/cases/a.sh"))
	f.CaseStop(CaseStop{Case: "/r/shell/a/cases/m.sh", SkipType: SkipTypeByMacro})
	f.CaseStop(CaseStop{Case: "/r/shell/a/cases/b.sh", SkipType: SkipTypeByTemp})

	f.CaseStopRetry(try("flaky.sh", 0, "first"))
	second := try("flaky.sh", 1, "second")
	second.TimedOut = true
	f.CaseStopRetry(second)
	final := pass("/r/shell/a/cases/flaky.sh")
	final.RetryCount = 2
	f.CaseStop(final)

	f.CaseStop(try("broken.sh", 1, "last")) // before its earlier try
	f.CaseStopRetry(try("broken.sh", 0, "early"))

	core := try("core.sh", 0, "core")
	core.HasCore = true
	f.CaseStop(core)
	f.TaskStop()

	text := func(s string) string { return "<![CDATA[\nEnvIdentify: EnvId=env1[host]\nHostname: h1\n" + s + "\n]]>" }
	want := `<?xml version="1.0" encoding="UTF-8"?>
<testsuites tests="6" failures="1" errors="1" skipped="2" time="-">
  <testsuite name="shell" tests="6" failures="1" errors="1" skipped="2" time="-" timestamp="-" hostname="h1">
    <properties>
      <property name="ctp_version" value="0.9.2.003"/>
      <property name="category" value="shell"/>
      <property name="os" value="linux"/>
      <property name="cubrid_build" value="11.5.0.1-abc"/>
      <property name="bits" value="64bits"/>
      <property name="testcase_branch" value="develop"/>
    </properties>
    <testcase classname="shell/a/cases" name="shell/a/cases/a.sh" file="/r/shell/a/cases/a.sh" time="1.500"></testcase>
    <testcase classname="shell/a/cases" name="shell/a/cases/m.sh" file="/r/shell/a/cases/m.sh" time="0.000">
      <skipped message="Skipped by macro"></skipped>
    </testcase>
    <testcase classname="shell/a/cases" name="shell/a/cases/b.sh" file="/r/shell/a/cases/b.sh" time="0.000">
      <skipped message="Skipped by bug"></skipped>
    </testcase>
    <testcase classname="shell/a/cases" name="shell/a/cases/flaky.sh" file="/r/shell/a/cases/flaky.sh" time="1.500">
      <flakyFailure message="Test failed" type="TestFailure">
        <stackTrace>` + text("first") + `</stackTrace>
      </flakyFailure>
      <flakyError message="timeout" type="Timeout">
        <stackTrace>` + text("second") + `</stackTrace>
      </flakyError>
    </testcase>
    <testcase classname="shell/a/cases" name="shell/a/cases/broken.sh" file="/r/shell/a/cases/broken.sh" time="2.000">
      <failure message="Test failed" type="TestFailure">` + text("last") + `</failure>
      <rerunFailure message="Test failed" type="TestFailure">
        <stackTrace>` + text("early") + `</stackTrace>
      </rerunFailure>
    </testcase>
    <testcase classname="shell/a/cases" name="shell/a/cases/core.sh" file="/r/shell/a/cases/core.sh" time="2.000">
      <error message="core file or fatal error found" type="CoreDump">` + text("core") + `</error>
    </testcase>
  </testsuite>
</testsuites>`
	got := regexp.MustCompile(`(<testsuites?[^>]*?) time="[0-9.]+"`).ReplaceAllString(read(t, dir, "linux_shell.xml"), `$1 time="-"`)
	got = regexp.MustCompile(`timestamp="[^"]*"`).ReplaceAllString(got, `timestamp="-"`)
	if got != want {
		t.Errorf("the report:\n%s\nwant:\n%s", got, want)
	}
}

// HOSTNAME as Java's concatenation reads it: "null" when it is not set, and
// the value, empty or not, when it is.
func TestTheBodySaysTheHostAsJavaWould(t *testing.T) {
	r := &report{category: "shell"}
	ev := CaseStop{Case: "/r/shell/a/cases/x.sh", EnvID: "e", ResultText: "nok"}
	t.Setenv("HOSTNAME", "")
	if b := r.failedRun(ev).Body; !strings.Contains(b, "\nHostname: \n") {
		t.Errorf("an empty HOSTNAME: %q", b)
	}
	os.Unsetenv("HOSTNAME")
	if b := r.failedRun(ev).Body; !strings.Contains(b, "\nHostname: null\n") {
		t.Errorf("no HOSTNAME: %q", b)
	}
	// A result Java's trim() empties has no body.
	ev.ResultText = " \x01 "
	if b := r.failedRun(ev).Body; b != "" {
		t.Errorf("a result of only control characters got a body: %q", b)
	}
}
