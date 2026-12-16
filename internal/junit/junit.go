// Package junit writes the JUnit XML report the shell and sql runners leave in
// their result directories.
//
// It is CTP's common writer since CUBRIDQA-1712 (cubrid-testtools #798) --
// JunitSuite, JunitCase and JunitXml -- and reproduces its bytes, not only its
// elements. gha-ci reads both reports line by line: its awk takes a case's name
// from `name="` after a space and the case's log from the result element's
// CDATA, and CircleCI splits shell cases by `file`. And the sql runner's records
// are held to CQT's byte for byte (TestTheRecordsAreCQTs, given a real run). So
// the attribute order, the indentation CTP's IndentingXMLStreamWriter produces,
// and what its XMLStreamWriter escapes are all kept. testdata/ holds reports
// CTP's own classes wrote, and the tests compare with them.
//
// Two differences are accepted, neither reachable from this runner's callers
// today: an empty Message, Type or File is left out where CTP writes an empty
// attribute (it leaves out only a null one), and invalid UTF-8 is replaced here
// byte by byte where CTP's decoder had already replaced it sequence by
// sequence.
package junit

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// CTPVersion is the ctp_version property: CTP's own version constant
// (com.navercorp.cubridqa.ctp.Version), which every report carries.
const CTPVersion = "0.9.2.003"

// Result is what a case came to.
type Result int

const (
	Passed Result = iota
	Failure
	Error
	Skipped
)

func (r Result) element() string {
	switch r {
	case Failure:
		return "failure"
	case Error:
		return "error"
	case Skipped:
		return "skipped"
	}
	return ""
}

// Case is one testcase element.
type Case struct {
	// Name is the case as a path relative to something stable; its directory
	// is the classname, the nearest thing to the class a JUnit test is in.
	Name string
	File string
	// Millis is written as seconds with three decimals.
	Millis int64
	Result Result
	// Message and Type are omitted when empty.
	Message, Type string
	// Body is the CDATA inside the result element, or inside a rerun's
	// stackTrace. Empty writes none.
	Body string
	// Reruns are the earlier tries of a retried case, in try order: Surefire's
	// flakyFailure/flakyError when the case finally passed, and
	// rerunFailure/rerunError when it did not.
	Reruns []Case
}

// PassedCase and SkippedCase are JunitCase.passed and JunitCase.skipped.
func PassedCase(name, file string, millis int64) Case {
	return Case{Name: name, File: file, Millis: millis, Result: Passed}
}

func SkippedCase(name, file, message string) Case {
	return Case{Name: name, File: file, Result: Skipped, Message: message}
}

// Suite is the testsuite element's header.
type Suite struct {
	Name     string
	Start    time.Time
	Hostname string
	// Millis is the suite's duration, set before Close.
	Millis int64
	props  [][2]string
}

// NewSuite is JunitSuite's constructor: the host's name, and ctp_version as the
// first property.
func NewSuite(name string, start time.Time) *Suite {
	s := &Suite{Name: name, Start: start, Hostname: hostname()}
	s.AddProperty("ctp_version", CTPVersion)
	return s
}

// AddProperty adds a property in order. An empty value is left out and a value
// is trimmed, as JunitSuite.addProperty does; a name already there keeps its
// place and takes the new value, as its LinkedHashMap does.
func (s *Suite) AddProperty(name, value string) {
	value = Trim(value)
	if value == "" {
		return
	}
	for i := range s.props {
		if s.props[i][0] == name {
			s.props[i][1] = value
			return
		}
	}
	s.props = append(s.props, [2]string{name, value})
}

// Trim is Java's String.trim: everything up to and including U+0020 goes from
// both ends, and nothing else does.
func Trim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
}

// hostname never asks DNS, which stalls where the name does not resolve.
func hostname() string {
	if h := strings.TrimSpace(os.Getenv("HOSTNAME")); h != "" {
		return h
	}
	if b, err := os.ReadFile("/proc/sys/kernel/hostname"); err == nil {
		if h := strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0]); h != "" {
			return h
		}
	}
	return "localhost"
}

// Writer is JunitXml: cases are appended as they end and not held in memory,
// and Close writes the report again, through a temporary file and a rename,
// with the counts that are only known then.
type Writer struct {
	mu         sync.Mutex
	path       string
	suite      *Suite
	f          *os.File
	w          *bufio.Writer
	casesStart int64

	tests, failures, errors, skipped int
}

// Create starts the report at path. Until Close it holds the header without
// counts and the cases written so far.
func Create(path string, s *Suite) (*Writer, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	head := header(s, "")
	if _, err := f.WriteString(head); err != nil {
		f.Close()
		os.Remove(path)
		return nil, err
	}
	return &Writer{path: path, suite: s, f: f, w: bufio.NewWriter(f), casesStart: int64(len(head))}, nil
}

// Path is where the report is.
func (x *Writer) Path() string { return x.path }

// Add appends a case, flushed so that a run that dies leaves what it had.
func (x *Writer) Add(c Case) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	writeCase(x.w, c)
	if err := x.w.Flush(); err != nil {
		return err
	}
	x.tests++
	switch c.Result {
	case Failure:
		x.failures++
	case Error:
		x.errors++
	case Skipped:
		x.skipped++
	}
	return nil
}

// Close writes the report with its counts.
func (x *Writer) Close() error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if err := x.w.Flush(); err != nil {
		x.f.Close()
		return err
	}
	if err := x.f.Close(); err != nil {
		return err
	}

	tmp := x.path + ".tmp"
	defer os.Remove(tmp) // already gone when the rename succeeded
	if err := x.rewrite(tmp); err != nil {
		return err
	}
	return os.Rename(tmp, x.path)
}

func (x *Writer) rewrite(tmp string) error {
	in, err := os.Open(x.path)
	if err != nil {
		return err
	}
	defer in.Close()
	if _, err := in.Seek(x.casesStart, io.SeekStart); err != nil {
		return err
	}
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	counts := fmt.Sprintf(` tests="%d" failures="%d" errors="%d" skipped="%d" time="%s"`,
		x.tests, x.failures, x.errors, x.skipped, seconds(x.suite.Millis))
	w := bufio.NewWriter(out)
	w.WriteString(header(x.suite, counts))
	if _, err := io.Copy(w, in); err != nil {
		out.Close()
		return err
	}
	w.WriteString("\n  </testsuite>\n</testsuites>")
	if err := w.Flush(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Discard drops a report that will not be finished.
func (x *Writer) Discard() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.f.Close()
	os.Remove(x.path)
}

// Rename moves a finished report. CTP names the shell report after the tested
// build only once the run is over.
func (x *Writer) Rename(path string) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if path == x.path {
		return nil
	}
	if err := os.Rename(x.path, path); err != nil {
		return err
	}
	x.path = path
	return nil
}

// header is the document up to the end of the properties. counts is empty in
// the report being written and filled in the finished one, where it follows
// the suite's name and also stands on testsuites.
func header(s *Suite, counts string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	b.WriteString("\n<testsuites" + counts + ">")
	b.WriteString("\n  <testsuite name=" + attr(s.Name) + counts +
		" timestamp=" + attr(s.Start.UTC().Format("2006-01-02T15:04:05")) +
		" hostname=" + attr(s.Hostname) + ">")
	b.WriteString("\n    <properties>")
	for _, p := range s.props {
		b.WriteString("\n      <property name=" + attr(p[0]) + " value=" + attr(p[1]) + "/>")
	}
	b.WriteString("\n    </properties>")
	return b.String()
}

// writeCase is JunitXml.writeCase, with IndentingXMLStreamWriter's layout: an
// element with children closes on a line of its own, one with only text -- or
// nothing -- closes where it ends.
func writeCase(w *bufio.Writer, c Case) {
	w.WriteString("\n    <testcase classname=" + attr(directoryOf(c.Name)) + " name=" + attr(c.Name))
	w.WriteString(" file=" + attr(c.File))
	w.WriteString(" time=" + attr(seconds(c.Millis)) + ">")
	children := false
	if c.Result != Passed {
		children = true
		el := c.Result.element()
		w.WriteString("\n      <" + el + messageAndType(c) + ">" + cdata(c.Body) + "</" + el + ">")
	}
	prefix := "rerun"
	if c.Result == Passed {
		prefix = "flaky"
	}
	for _, run := range c.Reruns {
		children = true
		el := prefix + "Failure"
		if run.Result == Error {
			el = prefix + "Error"
		}
		w.WriteString("\n      <" + el + messageAndType(run) + ">")
		w.WriteString("\n        <stackTrace>" + cdata(run.Body) + "</stackTrace>")
		w.WriteString("\n      </" + el + ">")
	}
	if children {
		w.WriteString("\n    </testcase>")
	} else {
		w.WriteString("</testcase>")
	}
}

func messageAndType(c Case) string {
	s := ""
	if c.Message != "" {
		s += " message=" + attr(c.Message)
	}
	if c.Type != "" {
		s += " type=" + attr(c.Type)
	}
	return s
}

// directoryOf is JunitCase.directoryOf: everything before the last slash, or
// the whole name when there is none or it is the first character.
func directoryOf(path string) string {
	if i := strings.LastIndexByte(path, '/'); i > 0 {
		return path[:i]
	}
	return path
}

// seconds is String.format("%.3f", millis / 1000.0), in integers.
func seconds(millis int64) string {
	sign := ""
	if millis < 0 {
		sign, millis = "-", -millis
	}
	return fmt.Sprintf("%s%d.%03d", sign, millis/1000, millis%1000)
}

// attr quotes an attribute value the way JDK 8's XMLStreamWriter does: the
// four characters below are escaped, and nothing else is -- a tab or a newline
// goes out as it is.
var attrEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

func attr(v string) string {
	return `"` + attrEscaper.Replace(strings.ToValidUTF8(v, "\uFFFD")) + `"`
}

// cdata is JunitXml.writeCData over cdataSafe. XML 1.0 allows TAB, LF and CR but
// no other C0 character, so those become '?'; CR is dropped, since written back
// it would come out as &#xD;; and "]]>", which would end the section, is split
// across two.
func cdata(text string) string {
	if text == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range text {
		switch {
		case r == '\r':
		case r <= 0x1F && r != '\t' && r != '\n':
			b.WriteByte('?')
		default:
			b.WriteRune(r)
		}
	}
	return "<![CDATA[" + strings.ReplaceAll(b.String(), "]]>", "]]]]><![CDATA[>") + "]]>"
}

// cubridRelBuild is CommonUtils.CUBRID_REL_BUILD.
var cubridRelBuild = regexp.MustCompile(`\((\d+)bit (.+?) build for `)

// ParseCubridRel reads the word size and the build type out of cubrid_rel's
// output: "(64bit optdebug build for Linux)" gives "64bit" and "optdebug". A
// space in the build type becomes '-', so it stays one word in a file name.
func ParseCubridRel(out string) (bits, buildType string, ok bool) {
	m := cubridRelBuild.FindStringSubmatch(out)
	if m == nil {
		return "", "", false
	}
	return m[1] + "bit", strings.ReplaceAll(m[2], " ", "-"), true
}
