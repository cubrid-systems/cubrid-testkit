package junit

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// golden builds, case for case, what testdata/Golden.java builds with CTP's
// own classes, and compares the bytes.
var goldenStart = time.UnixMilli(1765843200123)

func goldenSuite(t *testing.T, name string) *Suite {
	t.Helper()
	t.Setenv("HOSTNAME", "goldenhost")
	return NewSuite(name, goldenStart)
}

func compareGolden(t *testing.T, got, golden string) {
	t.Helper()
	g, err := os.ReadFile(got)
	if err != nil {
		t.Fatal(err)
	}
	w, err := os.ReadFile(filepath.Join("testdata", golden))
	if err != nil {
		t.Fatal(err)
	}
	if string(g) != string(w) {
		t.Errorf("%s differs from CTP's\n--- got\n%s\n--- want\n%s", golden, g, w)
	}
}

func write(t *testing.T, s *Suite, cases ...Case) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "report.xml")
	x, err := Create(path, s)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if err := x.Add(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := x.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAShellReportIsCTPsByteForByte(t *testing.T) {
	s := goldenSuite(t, "shell")
	s.AddProperty("category", "shell")
	s.AddProperty("os", "linux")
	s.AddProperty("cubrid_build", "11.5.0.3297-ce34603")
	s.AddProperty("bits", "64bits")
	s.AddProperty("testcase_branch", " develop ")
	s.AddProperty("empty", "")
	s.Millis = 3723004

	flaky := PassedCase("shell/_03_c/cases/flaky.sh", "/r/shell/_03_c/cases/flaky.sh", 10)
	flaky.Reruns = []Case{
		{Name: "shell/_03_c/cases/flaky.sh", File: "/r/shell/_03_c/cases/flaky.sh", Millis: 11,
			Result: Failure, Message: "Test failed", Type: "TestFailure", Body: "first try"},
		{Name: "shell/_03_c/cases/flaky.sh", File: "/r/shell/_03_c/cases/flaky.sh", Millis: 12,
			Result: Error, Message: "timeout", Type: "Timeout", Body: ""},
	}
	broken := Case{Name: "shell/_03_c/cases/broken.sh", File: "/r/shell/_03_c/cases/broken.sh", Millis: 20,
		Result: Failure, Message: "Test failed", Type: "TestFailure", Body: "last try",
		Reruns: []Case{{Name: "shell/_03_c/cases/broken.sh", File: "/r/shell/_03_c/cases/broken.sh", Millis: 21,
			Result: Failure, Message: "Test failed", Type: "TestFailure", Body: "first try"}}}

	got := write(t, s,
		PassedCase("shell/_01_a/cases/ok.sh", "/r/shell/_01_a/cases/ok.sh", 1234),
		Case{Name: "shell/_01_a/cases/nok.sh", File: "/r/shell/_01_a/cases/nok.sh", Millis: 5,
			Result: Failure, Message: "Test failed", Type: "TestFailure",
			Body: "\nEnvIdentify: EnvId=local\nHostname: h\nline one\r\nhas ]]> inside\x01 and\ttab\n"},
		Case{Name: "shell/_01_a/cases/hang.sh", File: "/r/shell/_01_a/cases/hang.sh", Millis: 720000,
			Result: Error, Message: "timeout", Type: "Timeout", Body: "\nbody\n"},
		Case{Name: "shell/_01_a/cases/core.sh", File: "/r/shell/_01_a/cases/core.sh", Millis: 99,
			Result: Error, Message: "core file or fatal error found", Type: "CoreDump"},
		SkippedCase("shell/_02_b/cases/skip.sh", "/r/shell/_02_b/cases/skip.sh", "Skipped by macro"),
		Case{Name: "shell/_02_b/cases/odd.sh", File: "/r/shell/_02_b/cases/odd.sh",
			Result: Error, Message: "Unknown test status", Type: "UnknownStatus"},
		flaky,
		broken,
		PassedCase("noslash.sh", "a&b<c>d\"e'f\tg\nh.sh", 1),
	)
	compareGolden(t, got, "shell.xml")
}

func TestAnSQLReportIsCTPsByteForByte(t *testing.T) {
	s := goldenSuite(t, "linux_sql_64bit_release")
	s.Millis = 42
	s.AddProperty("category", "sql")
	s.AddProperty("os", "linux")
	s.AddProperty("bits", "64bit")
	s.AddProperty("build_type", "release")
	s.AddProperty("cubrid_build", "11.5.0.3297")

	got := write(t, s,
		PassedCase("sql/_01/cases/a.sql", "cubrid-testcases/sql/_01/cases/a.sql", 7),
		Case{Name: "sql/_01/cases/b.sql", File: "cubrid-testcases/sql/_01/cases/b.sql", Millis: 8,
			Result: Failure, Message: "unexpected result", Type: "UnexpectedResult",
			Body: "[Query]\nselect 1;\n[Diff]\n-1\n+2\n"},
		Case{Name: "sql/_01/cases/c.sql", File: "cubrid-testcases/sql/_01/cases/c.sql", Millis: 9,
			Result: Error, Message: "core file found", Type: "CoreDump", Body: "core"},
		SkippedCase("sql/_01/cases/d.sql", "cubrid-testcases/sql/_01/cases/d.sql", "no answer file"),
	)
	compareGolden(t, got, "sql.xml")
}

func TestAnEmptyReportIsCTPsByteForByte(t *testing.T) {
	compareGolden(t, write(t, goldenSuite(t, "medium")), "empty.xml")
}

// Until Close the file holds what a run that dies would leave: the header
// without counts and the cases so far.
func TestAReportInProgressHasItsCases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.xml")
	x, err := Create(path, goldenSuite(t, "shell"))
	if err != nil {
		t.Fatal(err)
	}
	if err := x.Add(PassedCase("shell/a/cases/a.sh", "/r/a.sh", 1)); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := `<?xml version="1.0" encoding="UTF-8"?>
<testsuites>
  <testsuite name="shell" timestamp="2025-12-16T00:00:00" hostname="goldenhost">
    <properties>
      <property name="ctp_version" value="0.9.2.003"/>
    </properties>
    <testcase classname="shell/a/cases" name="shell/a/cases/a.sh" file="/r/a.sh" time="0.001"></testcase>`
	if string(b) != want {
		t.Errorf("got\n%s\nwant\n%s", b, want)
	}
	x.Discard()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("a discarded report is still there: %v", err)
	}
}

func TestParseCubridRel(t *testing.T) {
	for out, want := range map[string][2]string{
		"CUBRID 11.5.0 (11.5.0.3297-ce34603) (64bit optdebug build for Linux) (Dec 15 2026)": {"64bit", "optdebug"},
		"CUBRID 11.4 (11.4.5.1875-74d17e9) (64bit release build for Linux) (Apr 1 2026)":     {"64bit", "release"},
		"CUBRID 11.5 (11.5.0.1) (64bit coverage debug build for linux_gnu) (x)":              {"64bit", "coverage-debug"},
	} {
		bits, typ, ok := ParseCubridRel(out)
		if !ok || bits != want[0] || typ != want[1] {
			t.Errorf("%q: got %q %q %v, want %q %q", out, bits, typ, ok, want[0], want[1])
		}
	}
	if _, _, ok := ParseCubridRel("Test_Build_URL=http://x/CUBRID-11.5.0.3297-Linux.x86_64.sh"); ok {
		t.Error("a line with no build type was read as one")
	}
}

// Values the goldens do not reach, checked against CTP's classes by hand.
func TestNegativeMillisKeepTheirSign(t *testing.T) {
	for ms, want := range map[int64]string{-5: "-0.005", -1234: "-1.234", -1500: "-1.500", 0: "0.000", 1500: "1.500"} {
		if got := seconds(ms); got != want {
			t.Errorf("%d: got %s, want %s", ms, got, want)
		}
	}
}

func TestPropertiesAreTrimmedAsJavaTrims(t *testing.T) {
	s := NewSuite("x", goldenStart)
	s.AddProperty("controls", " \x01 ")        // all <= U+0020: empty, so left out
	s.AddProperty("nbsp", "\u00a0value\u00a0") // U+00A0 is above U+0020: kept
	s.AddProperty("branch", "first")
	s.AddProperty("branch", "second") // keeps its place, takes the new value
	got := ""
	for _, p := range s.props {
		got += p[0] + "=" + p[1] + ";"
	}
	if want := "ctp_version=0.9.2.003;nbsp=\u00a0value\u00a0;branch=second;"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAnAttributeIsAlwaysValidUTF8(t *testing.T) {
	if got := attr("a\xe2\x82b"); got != "\"a\uFFFDb\"" {
		t.Errorf("got %q", got)
	}
}
