package main_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// stdoutRun is a glu run in an empty working directory with a TMPDIR of its
// own, so that files left behind show up.
type stdoutRun struct {
	cmd            *exec.Cmd
	cwd, tmp       string
	stdout, stderr bytes.Buffer
}

func newStdoutRun(t *testing.T, stdin string, args ...string) *stdoutRun {
	t.Helper()
	r := &stdoutRun{cwd: t.TempDir(), tmp: t.TempDir()}
	r.cmd = exec.Command(gluBinary, append([]string{"--source-date-epoch=" + fixedEpoch}, args...)...)
	r.cmd.Dir = r.cwd
	r.cmd.Env = append(os.Environ(), "TMPDIR="+r.tmp, "TMP="+r.tmp, "TEMP="+r.tmp, "GLUPATH=")
	r.cmd.Stdin = strings.NewReader(stdin)
	r.cmd.Stdout = &r.stdout
	r.cmd.Stderr = &r.stderr
	return r
}

// run runs glu and returns the exit code.
func (r *stdoutRun) run(t *testing.T) int {
	t.Helper()
	err := r.cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return r.cmd.ProcessState.ExitCode()
}

func (r *stdoutRun) checkNothingLeft(t *testing.T) {
	t.Helper()
	for _, dir := range []string{r.cwd, r.tmp} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			t.Errorf("left behind: %s", filepath.Join(dir, e.Name()))
		}
	}
}

// crossRef needs a second pass for the page number.
const crossRef = `<html><head><title>T</title><style>a::after { content: target-counter(attr(href), page) }</style></head>
<body><p><a href="#x">see page </a></p><h1 id="x" style="break-before: page">Chapter</h1></body></html>`

func TestOutputToStdout(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "in.html")
	if err := os.WriteFile(file, []byte(crossRef), 0o644); err != nil {
		t.Fatal(err)
	}
	ref := newStdoutRun(t, "", "-q", "--log-file=-", "-o", filepath.Join(dir, "ref.pdf"), file)
	if code := ref.run(t); code != 0 {
		t.Fatalf("reference: exit %d\n%s", code, ref.stderr.String())
	}
	want, err := os.ReadFile(filepath.Join(dir, "ref.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]*stdoutRun{
		"stdin":     newStdoutRun(t, crossRef, "--input-format=html", "-o", "-", "-"),
		"file":      newStdoutRun(t, "", "-o", "-", file),
		"quiet":     newStdoutRun(t, crossRef, "-q", "--input-format=html", "-o", "-", "-"),
		"json logs": newStdoutRun(t, crossRef, "--log-format=json", "--input-format=html", "-o", "-", "-"),
	} {
		t.Run(name, func(t *testing.T) {
			if code := r.run(t); code != 0 {
				t.Fatalf("exit %d\n%s", code, r.stderr.String())
			}
			if !bytes.Equal(r.stdout.Bytes(), want) {
				t.Errorf("stdout (%d bytes) differs from the PDF file (%d bytes)", r.stdout.Len(), len(want))
			}
			if got := r.stderr.Len() > 0; got == (name == "quiet") {
				t.Errorf("log on stderr: %v\n%s", got, r.stderr.String())
			}
			r.checkNothingLeft(t)
		})
	}
}

// What Lua prints must not end up in the PDF.
func TestOutputToStdoutLuaPrint(t *testing.T) {
	body := "```{lua}\nprint(\"from print\")\nio.write(\"from write\")\nos.execute(\"echo from execute\")\n```\n\nText\n"
	r := newStdoutRun(t, body, "-q", "--input-format=md", "-o", "-", "-")
	if code := r.run(t); code != 0 {
		t.Fatalf("exit %d\n%s", code, r.stderr.String())
	}
	if !bytes.HasPrefix(r.stdout.Bytes(), []byte("%PDF-")) || bytes.Contains(r.stdout.Bytes(), []byte("from ")) {
		t.Errorf("stdout is not just the PDF, it starts with %q", r.stdout.Bytes()[:min(40, r.stdout.Len())])
	}
	for _, s := range []string{"from print", "from write", "from execute"} {
		if !strings.Contains(r.stderr.String(), s) {
			t.Errorf("%q missing on stderr: %s", s, r.stderr.String())
		}
	}
	r.checkNothingLeft(t)
}

func TestOutputToStdoutErrors(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"in.md": "Text\n", "in.lua": "print('ran')\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	md, script := filepath.Join(dir, "in.md"), filepath.Join(dir, "in.lua")
	for _, c := range []struct {
		name, stdin string
		args        []string
		code        int
	}{
		{"watch", "", []string{"--watch", md}, 2},
		{"markdown", "", []string{"--markdown", md}, 2},
		{"html", "", []string{"--html", md}, 2},
		{"lua file", "", []string{script}, 2},
		{"lua stdin", "print('ran')", []string{"--input-format=lua", "-"}, 2},
		{"lua error", "```{lua}\nerror('x')\n```\n", []string{"--input-format=md", "-"}, 4},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newStdoutRun(t, c.stdin, append([]string{"-o", "-"}, c.args...)...)
			if code := r.run(t); code != c.code {
				t.Errorf("exit %d, want %d\n%s", code, c.code, r.stderr.String())
			}
			if r.stdout.Len() > 0 {
				t.Errorf("stdout: %q", r.stdout.String())
			}
			r.checkNothingLeft(t)
		})
	}
}

// As with a file, the PDF of the last pass is there when aux does not
// converge.
func TestOutputToStdoutAuxNotConverged(t *testing.T) {
	r := newStdoutRun(t, crossRef, "-q", "--max-passes=1", "--input-format=html", "-o", "-", "-")
	if code := r.run(t); code != 6 {
		t.Errorf("exit %d, want 6\n%s", code, r.stderr.String())
	}
	if !bytes.HasPrefix(r.stdout.Bytes(), []byte("%PDF-")) {
		t.Errorf("no PDF on stdout (%d bytes)", r.stdout.Len())
	}
	r.checkNothingLeft(t)
}

// A run that is stopped removes its temporary files, which hold the document.
func TestOutputToStdoutInterrupted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no SIGTERM")
	}
	r := newStdoutRun(t, "```{lua}\nwhile true do end\n```\n", "-q", "--input-format=md", "-o", "-", "-")
	if err := r.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		if dirs, _ := filepath.Glob(filepath.Join(r.tmp, "glu-stdout-*")); len(dirs) > 0 {
			break
		}
		if time.Since(start) > 10*time.Second {
			r.cmd.Process.Kill()
			t.Fatal("no temporary directory")
		}
	}
	r.cmd.Process.Signal(syscall.SIGTERM)
	r.cmd.Wait()
	if code := r.cmd.ProcessState.ExitCode(); code != 143 {
		t.Errorf("exit %d, want 143", code)
	}
	r.checkNothingLeft(t)
}
