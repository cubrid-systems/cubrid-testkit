package patch

import (
	"context"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cubrid-systems/cubrid-testkit/internal/exec"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The patch for a case is found by the case's own path, so a reader looking for
// what was changed looks in the same place twice.
func TestAPatchIsFoundByTheCasePath(t *testing.T) {
	scenario := t.TempDir()
	pdir := t.TempDir()
	script := filepath.Join(scenario, "_02_beta", "x", "cases", "x.sh")
	writeFile(t, script, "echo hi\n")
	writeFile(t, filepath.Join(pdir, "_02_beta~x.patch"), "")
	writeFile(t, filepath.Join(pdir, "_99_gone~y.patch"), "")

	p, err := Load(pdir, scenario, ".sh", []string{script})
	if err != nil {
		t.Fatal(err)
	}
	if got := p.For(script); got == "" {
		t.Fatal("the patch beside the case was not found")
	}
	if p.Count() != 1 {
		t.Errorf("count %d, want 1", p.Count())
	}
	// A patch with no case is reported, not fatal: a corpus filtered to one
	// family should not have to carry every patch.
	if len(p.orphans) != 1 || !strings.Contains(p.orphans[0], "_99_gone") {
		t.Errorf("the orphan should be named: %v", p.orphans)
	}
	said := strings.Join(p.Describe(), "\n")
	if !strings.Contains(said, "not the corpus") {
		t.Error("the run must say the verdicts are about the patched case")
	}
	if !strings.Contains(said, "_99_gone") {
		t.Error("the orphan should appear in what the run prints")
	}
}

// The name drops the two segments that carry no information.
func TestPatchNameDropsWhatCarriesNoInformation(t *testing.T) {
	for _, c := range []struct{ script, want string }{
		{"/c/_01_alpha/_02_beta/case_a/cases/case_a.sh", "_01_alpha~_02_beta~case_a"},
		{"/c/_03_gamma/_02_delta01/cases/_02_delta01.sh", "_03_gamma~_02_delta01"},
		// A directory with more than one case keeps both names, because there
		// the file name is the only thing telling them apart.
		{"/c/_01_alpha/_02_beta/case_b/01_first/cases/01_first.sh", "_01_alpha~_02_beta~case_b~01_first"},
		{"/elsewhere/x.sh", ""},
	} {
		if got := Name("/c", c.script, ".sh"); got != c.want {
			t.Errorf("Name(%s) = %q, want %q", c.script, got, c.want)
		}
	}
}

// The corpus has to come out as it went in whether or not the run had an
// overlay, so the revert is explicit rather than a side effect of the reclaim.
func TestTheCaseIsPutBack(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "x.sh")
	const original = "echo hi\n"
	writeFile(t, script, original)
	patch := filepath.Join(dir, "p.patch")
	writeFile(t, patch, `--- x.sh
+++ x.sh
@@ -1 +1 @@
-echo hi
+echo hello
`)
	if out, err := osexec.Command("bash", "-c", ApplyScript(dir, patch)).CombinedOutput(); err != nil {
		t.Fatalf("apply: %v: %s", err, out)
	}
	if b, _ := os.ReadFile(script); string(b) == original {
		t.Fatal("the patch did not change the case")
	}
	if out, err := osexec.Command("bash", "-c", RevertScript(dir, patch)).CombinedOutput(); err != nil {
		t.Fatalf("revert: %v: %s", err, out)
	}
	if b, _ := os.ReadFile(script); string(b) != original {
		t.Errorf("the case was not put back:\n%q", b)
	}
	// A second revert has nothing to undo and must not re-apply it backwards.
	_ = osexec.Command("bash", "-c", RevertScript(dir, patch)).Run()
	if b, _ := os.ReadFile(script); string(b) != original {
		t.Errorf("reverting twice changed the case:\n%q", b)
	}
}

func TestNoPatchDirectoryIsTheOrdinaryCase(t *testing.T) {
	p, err := Load("", "/x", ".sh", nil)
	if err != nil || p != nil {
		t.Fatalf("an unset case_patch_dir must be nothing at all: %v %v", p, err)
	}
	if p.Count() != 0 || p.For("/x/y.sh") != "" || p.Describe() != nil {
		t.Error("a nil Set has to be usable")
	}
}

// A patch that no longer fits means the case moved, and the run must refuse
// rather than quietly answer a question nobody asked.
func TestApplyRefusesAPatchThatDoesNotFit(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "x.sh"), "this is not what the patch expects\n")
	patch := filepath.Join(dir, "p.patch")
	writeFile(t, patch, `--- x.sh
+++ x.sh
@@ -1 +1 @@
-echo hi
+echo hello
`)
	before, _ := os.ReadFile(filepath.Join(dir, "x.sh"))
	if err := osexec.Command("bash", "-c", ApplyScript(dir, patch)).Run(); err == nil {
		t.Fatal("a patch that does not apply must fail")
	}
	after, _ := os.ReadFile(filepath.Join(dir, "x.sh"))
	if string(before) != string(after) {
		t.Errorf("a refused patch changed the file anyway:\n%s", after)
	}
	// And the reject files a failed patch would leave behind are not wanted in
	// a case directory that is about to be compared against answers.
	for _, junk := range []string{"x.sh.orig", "x.sh.rej"} {
		if _, err := os.Stat(filepath.Join(dir, junk)); err == nil {
			t.Errorf("%s was left behind", junk)
		}
	}
}

func TestApplyIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "x.sh"), "echo hi\n")
	patch := filepath.Join(dir, "p.patch")
	writeFile(t, patch, `--- x.sh
+++ x.sh
@@ -1 +1 @@
-echo hi
+echo hello
`)
	for i := 0; i < 2; i++ {
		if out, err := osexec.Command("bash", "-c", ApplyScript(dir, patch)).CombinedOutput(); err != nil && i == 0 {
			t.Fatalf("first apply failed: %v: %s", err, out)
		}
	}
	got, _ := os.ReadFile(filepath.Join(dir, "x.sh"))
	if strings.TrimSpace(string(got)) != "echo hello" {
		t.Errorf("applying twice should not reverse it: %q", got)
	}
}

// What a run intended to patch and what it did are not the same thing, and a
// reader of finished results has only the files: feedback.log keeps a case's
// console output for failures only, so an OK case that ran patched leaves no
// trace there at all.
func TestTheRunRecordsWhatItActuallyPatched(t *testing.T) {
	dir := t.TempDir()
	p := &Set{dir: "$TESTKIT_PATCHES/shell"}

	// Nothing applied, nothing written: the file's presence is itself the
	// answer to "did this run patch anything".
	if err := p.Report(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "patched.txt")); err == nil {
		t.Fatal("a run that patched nothing should not leave a record saying it did")
	}

	p.Applied("/c/shell/_02_beta/x/cases/x.sh", "$TESTKIT_PATCHES/shell/_02_beta~x.patch")
	p.Applied("/c/shell/_01_alpha/y/cases/y.sh", "$TESTKIT_PATCHES/shell/_01_alpha~y.patch")
	if err := p.Report(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "patched.txt"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{"_02_beta/x/cases/x.sh", "_01_alpha~y.patch", "verdicts are about the patched case"} {
		if !strings.Contains(text, want) {
			t.Errorf("the record should carry %q:\n%s", want, text)
		}
	}
	// Sorted, so two runs of the same corpus produce a file that diffs cleanly.
	if strings.Index(text, "_01_alpha/y") > strings.Index(text, "_02_beta/x") {
		t.Error("the record should be sorted")
	}
}

// A command's own exit status and the runner's ability to run it are different
// facts, and Run keeps them apart: a non-zero exit comes back in the Result with
// a nil error. Checking only the error therefore gets both cases wrong -- it
// calls a transport failure "the case changed upstream", and it calls a patch
// that really did not apply a success, running the case unpatched while the run
// claims it was patched.
func TestAFailedPatchAndAFailedCommandAreDifferent(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "x.sh"), "this is not what the patch expects\n")
	patch := filepath.Join(dir, "p.patch")
	writeFile(t, patch, `--- x.sh
+++ x.sh
@@ -1 +1 @@
-echo hi
+echo hello
`)
	ch := &exec.Local{}
	res, err := ch.Run(context.Background(), ApplyScript(dir, patch))
	if err != nil {
		t.Fatalf("the command ran, so err must be nil; the failure belongs in the Result: %v", err)
	}
	if res.ExitCode == 0 {
		t.Fatal("a patch that does not apply must leave a non-zero exit code in the Result")
	}
}

// A patch that matched and never ran must be named. A run announced "6 cases
// will run against a compatibility patch", applied none, and said nothing: the
// verdicts were about the unpatched corpus and patched.txt was simply absent,
// which reads as "no patches were configured".
func TestAPatchThatMatchedAndDidNotRunIsNamed(t *testing.T) {
	p := &Set{dir: "/p", byCase: map[string]string{
		"/c/a/cases/a.sh": "/p/a.patch",
		"/c/b/cases/b.sh": "/p/b.patch",
	}}
	if got := p.Unapplied(); len(got) != 2 {
		t.Fatalf("nothing applied and %d reported unapplied", len(got))
	}
	p.Applied("/c/a/cases/a.sh", "/p/a.patch")
	got := p.Unapplied()
	if len(got) != 1 || got[0] != "/c/b/cases/b.sh" {
		t.Errorf("after applying one, unapplied is %v", got)
	}
	p.Applied("/c/b/cases/b.sh", "/p/b.patch")
	if got := p.Unapplied(); len(got) != 0 {
		t.Errorf("everything applied and %v is still reported", got)
	}
	var nilp *Set
	if got := nilp.Unapplied(); got != nil {
		t.Errorf("a nil Set reported %v", got)
	}
}
