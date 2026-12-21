package shellsuite

import (
	"bufio"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"testing"
)

// Every vector in testdata/ctpoutput/jdk8.txt is what JDK 8 made of the input
// on CTP's local path and on its SSH path, measured with Vec.java beside it, and
// ctpOutput has to make the same bytes on each.
func TestCTPOutputMatchesJDK8(t *testing.T) {
	f, err := os.Open("testdata/ctpoutput/jdk8.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 3 {
			t.Fatalf("bad vector %q", line)
		}
		in := vector(t, f[0])
		for i, overSSH := range []bool{false, true} {
			want := vector(t, f[1+i])
			if got := ctpOutput(in, overSSH); got != want {
				t.Errorf("ctpOutput(%s, ssh=%v) = %x, JDK 8 made %x", f[0], overSSH, got, want)
			}
		}
		n++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n < 2000 {
		t.Fatalf("only %d vectors read", n)
	}
}

// vector expands a field of jdk8.txt: hex bytes, or "<n>a:<hex>" for n bytes of
// 'a' in front of them.
func vector(t *testing.T, field string) string {
	t.Helper()
	n := 0
	if i := strings.Index(field, "a:"); i > 0 {
		var err error
		if n, err = strconv.Atoi(field[:i]); err != nil {
			t.Fatalf("bad vector field %q", field)
		}
		field = field[i+2:]
	}
	b, err := hex.DecodeString(field)
	if err != nil {
		t.Fatalf("bad vector field %q: %v", field, err)
	}
	return strings.Repeat("a", n) + string(b)
}

// The three changes the gate found, as they appeared in its logs.
func TestCTPOutputCases(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"loaddb -v progress", "Class table1\n10 instances\r20 instances\rtable1 20 instances\n",
			"Class table1\n10 instances\n20 instances\ntable1 20 instances"},
		{"EUC-KR in a sed expression", "s/\xc0\xc7[[:space:]]*\n", "s/\uFFFD\uFFFD[[:space:]]*"},
		{"the monitor's case-tree kill", "KILL TESTCASE TREE (itrack_10003.sh):1177 \n",
			"KILL TESTCASE TREE (itrack_10003.sh):1177"},
		{"CRLF", "a\r\nb\r\n", "a\nb"},
		{"nothing", "", ""},
		{"blank lines inside stay", "a\n\n\nb\n", "a\n\n\nb"},
	}
	for _, c := range cases {
		if got := ctpOutput(c.in, false); got != c.want {
			t.Errorf("%s: ctpOutput(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// Over SSH CTP does not read lines, so a "\r" stays; decoding and trimming
// still happen.
func TestCTPOutputOverSSH(t *testing.T) {
	if got := ctpOutput("a\rb\r\n", true); got != "a\rb" {
		t.Errorf("ctpOutput over SSH = %q, want %q", got, "a\rb")
	}
	if got := ctpOutput(" s/\xc0\xc7/ \n", true); got != "s/\uFFFD\uFFFD/" {
		t.Errorf("ctpOutput over SSH = %q", got)
	}
}

func TestJavaTrim(t *testing.T) {
	// NUL and the other controls go, as in String.trim; a no-break space stays.
	if got := javaTrim("\x00\t a b \x1f\n"); got != "a b" {
		t.Errorf("javaTrim = %q", got)
	}
	if got := javaTrim("\u00a0a\u00a0"); got != "\u00a0a\u00a0" {
		t.Errorf("javaTrim took a no-break space: %q", got)
	}
}
