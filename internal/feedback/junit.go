package feedback

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/cubrid-systems/cubrid-testkit/internal/junit"
)

// report is the shell runner's JUnit report, as CTP's shell FeedbackFile writes
// it since CUBRIDQA-1712 and CUBRIDQA-1709 (cubrid-testtools #798, #797).
//
// The file opens as linux_<category>.xml when the task starts and is renamed to
// linux_<category>_<bits>_<build type>.xml when it is finished, from the tested
// build's cubrid_rel; without one the name stays. It was test-<category>.xml
// before #797. The writer is internal/junit, whose bytes are CTP's.
type report struct {
	x        *junit.Writer
	suite    *junit.Suite
	dir      string
	category string
	rel      string
	runs     map[string]*caseRuns
}

// Build is what the report says about the tested build, set before the task
// starts.
type Build struct {
	// ID and Bits are the build id and "64bits" or "32bits", as
	// main_snapshot.properties has them; Branch is testcase_git_branch.
	ID, Bits, Branch string
	// Rel is cubrid_rel's output, which names the finished report. Empty keeps
	// the name it opened with.
	Rel string
}

// caseRuns holds a retried case until all of its tries are in. A retry can be
// handed out before the try that failed has reported, so the last try may
// arrive first: it waits until the earlier tries it counts have come.
type caseRuns struct {
	earlier    map[int]junit.Case
	last       *junit.Case
	earlierFor int
}

func openReport(dir, category string, b Build, start time.Time) (*report, error) {
	s := junit.NewSuite(category, start)
	s.AddProperty("category", category)
	s.AddProperty("os", "linux")
	s.AddProperty("cubrid_build", b.ID)
	s.AddProperty("bits", b.Bits)
	s.AddProperty("testcase_branch", b.Branch)
	x, err := junit.Create(filepath.Join(dir, "linux_"+category+".xml"), s)
	if err != nil {
		return nil, fmt.Errorf("test report: %w", err)
	}
	return &report{x: x, suite: s, dir: dir, category: category, rel: b.Rel, runs: map[string]*caseRuns{}}, nil
}

// passed, skipped and unknown are the three outcomes that are never retried.
func (r *report) passed(ev CaseStop) {
	r.record(ev.Case, junit.PassedCase(caseRelative(ev.Case, r.category), ev.Case, ev.Elapsed.Milliseconds()), ev.RetryCount)
}

func (r *report) skipped(ev CaseStop, message string) {
	r.record(ev.Case, junit.SkippedCase(caseRelative(ev.Case, r.category), ev.Case, message), 0)
}

func (r *report) unknown(ev CaseStop) {
	r.record(ev.Case, junit.Case{Name: caseRelative(ev.Case, r.category), File: ev.Case,
		Millis: ev.Elapsed.Milliseconds(), Result: junit.Error,
		Message: "Unknown test status", Type: "UnknownStatus"}, 0)
}

func (r *report) failed(ev CaseStop) {
	r.record(ev.Case, r.failedRun(ev), ev.RetryCount)
}

// retried records a try that is going back into the queue. Only a failed one is
// kept: it becomes a flakyFailure or rerunFailure of the case.
func (r *report) retried(ev CaseStop) {
	if ev.Success {
		return
	}
	c := r.runsOf(ev.Case)
	c.earlier[ev.RetryCount] = r.failedRun(ev)
	if c.last != nil && len(c.earlier) >= c.earlierFor {
		r.write(ev.Case)
	}
}

// failedRun is a failed try: a core or a fatal error is an error, so is a
// timeout, and anything else is a failure.
func (r *report) failedRun(ev CaseStop) junit.Case {
	c := junit.Case{Name: caseRelative(ev.Case, r.category), File: ev.Case, Millis: ev.Elapsed.Milliseconds()}
	if junit.Trim(ev.ResultText) != "" {
		c.Body = "\nEnvIdentify: " + ev.EnvID + "\nHostname: " + javaEnv("HOSTNAME") + "\n" + ev.ResultText + "\n"
	}
	switch {
	case ev.HasCore:
		c.Result, c.Message, c.Type = junit.Error, "core file or fatal error found", "CoreDump"
	case ev.TimedOut:
		c.Result, c.Message, c.Type = junit.Error, "timeout", "Timeout"
	default:
		c.Result, c.Message, c.Type = junit.Failure, "Test failed", "TestFailure"
	}
	return c
}

func (r *report) record(testCase string, last junit.Case, earlierFor int) {
	c := r.runsOf(testCase)
	c.last, c.earlierFor = &last, earlierFor
	if len(c.earlier) >= earlierFor {
		r.write(testCase)
	}
}

func (r *report) runsOf(testCase string) *caseRuns {
	c := r.runs[testCase]
	if c == nil {
		c = &caseRuns{earlier: map[int]junit.Case{}}
		r.runs[testCase] = c
	}
	return c
}

// write adds the case with its earlier tries in try order. Surefire makes the
// first failed try the case; CTP keeps the last, so gha-ci shows the log of
// the try that decided it.
func (r *report) write(testCase string) {
	c := r.runs[testCase]
	delete(r.runs, testCase)
	tries := make([]int, 0, len(c.earlier))
	for n := range c.earlier {
		tries = append(tries, n)
	}
	sort.Ints(tries)
	last := *c.last
	for _, n := range tries {
		last.Reruns = append(last.Reruns, c.earlier[n])
	}
	if err := r.x.Add(last); err != nil {
		fmt.Fprintf(os.Stderr, "Error writing testcase: %v\n", err)
	}
}

// close writes what is complete, drops tries whose last try never came -- the
// case has no result to write -- and names the report after the tested build.
// Cases still waiting are written in name order; CTP writes them in its
// HashMap's, and reaching here at all needs a try whose report never came.
func (r *report) close() error {
	pending := make([]string, 0, len(r.runs))
	for testCase, c := range r.runs {
		if c.last != nil {
			pending = append(pending, testCase)
		}
	}
	sort.Strings(pending)
	for _, testCase := range pending {
		r.write(testCase)
	}
	r.runs = nil
	r.suite.Millis = time.Since(r.suite.Start).Milliseconds()
	// Named even when the close failed, as finalizeXmlWriter names it.
	err := r.x.Close()
	if bits, typ, ok := junit.ParseCubridRel(r.rel); ok {
		named := filepath.Join(r.dir, "linux_"+r.category+"_"+bits+"_"+typ+".xml")
		if rerr := r.x.Rename(named); rerr != nil {
			fmt.Fprintf(os.Stderr, "Error naming XML file by cubrid_rel: %v\n", rerr)
		}
	}
	return err
}

// javaEnv is what Java's string concatenation makes of System.getenv: "null"
// for a variable that is not set, and the value -- empty or not -- for one
// that is.
func javaEnv(name string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return "null"
}

// caseRelative is the case's name in the report: everything from the category
// directory on, so a case reads the same whatever absolute path it was found
// under. A path without that directory is kept whole.
func caseRelative(testCase, category string) string {
	if testCase == "" || category == "" {
		return testCase
	}
	if i := strings.Index(testCase, "/"+category+"/"); i != -1 {
		return testCase[i+1:]
	}
	return testCase
}
