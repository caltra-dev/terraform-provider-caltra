package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const footer = "Summary.\r\n\r\n🤖 Generated with [Claude Code](https://claude.com/claude-code)\r\n\r\n"

// squash is the commit message GitHub builds from a PR body when the branch
// commits carry co-author trailers: its footer follows the declaration.
const squash = "Title (#4)\r\n\r\n" + footer + "Release-Mode: fast\r\n\r\n---------\r\n\r\nCo-authored-by: A <a@example.com>\r\n"

func TestParseMode(t *testing.T) {
	cases := []struct {
		name, message string
		want          Mode
		err           string
	}{
		{"real squash shape with GitHub footer", squash, Fast, ""},
		{"fast after footer with CRLF", footer + "Release-Mode: fast\r\n", Fast, ""},
		{"full", "Title\n\nRelease-Mode: full\n", Full, ""},
		{"middle of the description", "Title\n\nRelease-Mode: full\n\n## Details\n\nMore prose.\n", Full, ""},
		{"no trailing newline", "Release-Mode: fast", Fast, ""},
		{"repeated value", "Title\n\nRelease-Mode: full\nRelease-Mode: full\n", Full, ""},
		{"with other trailers", "Title\n\nCo-Authored-By: A <a@example.com>\nRelease-Mode: fast\n", Fast, ""},
		{"missing", footer, "", "missing"},
		{"empty", "", "", "missing"},
		{"mid-line mention only", "We use Release-Mode: fast here.\n", "", "missing"},
		{"indented", "  Release-Mode: fast\n", "", "missing"},
		{"lowercase key", "release-mode: fast\n", "", "missing"},
		{"inline code mention", "Set `Release-Mode: full` for risky changes.\n", "", "missing"},
		{"unknown", "Title\n\nRelease-Mode: quick\n", "", "unknown"},
		{"wrong case value", "Title\n\nRelease-Mode: Fast\n", "", "unknown"},
		{"empty value", "Title\n\nRelease-Mode:\n", "", "unknown"},
		{"conflicting", "Title\n\nRelease-Mode: fast\nRelease-Mode: full\n", "", "conflicting"},
		{"conflicting across paragraphs", "Release-Mode: full\n\nProse.\n\nRelease-Mode: fast\n", "", "conflicting"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseMode(c.message)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("want error containing %q, got %v (%q)", c.err, err, got)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

func TestParseVersion(t *testing.T) {
	for _, ok := range []string{"0.0.0", "0.4.0", "10.20.30"} {
		if _, err := ParseVersion(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "v0.4.0", "0.4", "0.4.0-rc.1", "01.2.3", "1.2.3\n"} {
		if _, err := ParseVersion(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

type repo struct {
	t *testing.T
	Git
}

func newRepo(t *testing.T) repo {
	r := repo{t, Git{Dir: t.TempDir()}}
	r.git("init", "-q", "-b", "main")
	r.git("config", "user.email", "test@example.com")
	r.git("config", "user.name", "Test")
	r.git("config", "commit.gpgsign", "false")
	return r
}

func (r repo) git(args ...string) string {
	r.t.Helper()
	out, err := r.run("", args...)
	if err != nil {
		r.t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

// commit writes the files (an empty content deletes one) and commits them.
func (r repo) commit(message string, files map[string]string) string {
	r.t.Helper()
	for name, content := range files {
		path := filepath.Join(r.Dir, name)
		if content == "" {
			_ = os.Remove(path)
			continue
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			r.t.Fatal(err)
		}
	}
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", message)
	return r.git("rev-parse", "HEAD")
}

func TestPullRequest(t *testing.T) {
	r := newRepo(t)
	bootstrap := r.commit("Initial", map[string]string{"main.go": "package main\n"})
	base := r.commit("Record the current release", map[string]string{VersionFile: "0.3.0\n"})

	// Without VERSION or tags, introducing the file publishes nothing.
	if got, err := r.PullRequest(bootstrap, base, ""); err != nil || got.Release {
		t.Fatalf("introducing VERSION without tags: %+v, %v", got, err)
	}
	r.git("tag", "v0.2.0", bootstrap)
	r.git("tag", "v0.3.0", bootstrap)
	r.git("tag", "vnext", bootstrap)
	// Introducing VERSION at the latest published tag publishes nothing.
	if got, err := r.PullRequest(bootstrap, base, ""); err != nil || got.Release || got.Mode != None {
		t.Fatalf("introducing VERSION: %+v, %v", got, err)
	}
	// Introducing it above the latest tag is a release that needs a trailer.
	r.git("checkout", "-q", "-b", "intro", bootstrap)
	intro := r.commit("Introduce at 0.4.0", map[string]string{VersionFile: "0.4.0\n"})
	if _, err := r.PullRequest(bootstrap, intro, footer); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("introducing a new version without a trailer: %v", err)
	}
	if got, err := r.PullRequest(bootstrap, intro, footer+"Release-Mode: fast"); err != nil || got.Mode != Fast {
		t.Fatalf("introducing a new version: %+v, %v", got, err)
	}
	r.git("checkout", "-q", "main")
	code := r.commit("Change code", map[string]string{"main.go": "package main\n\nfunc main() {}\n"})
	if got, err := r.PullRequest(base, code, "no trailer"); err != nil || got.Release {
		t.Fatalf("code-only change: %+v, %v", got, err)
	}
	reformat := r.commit("Reformat VERSION", map[string]string{VersionFile: "0.3.0"})
	if got, err := r.PullRequest(base, reformat, ""); err != nil || got.Release {
		t.Fatalf("same version: %+v, %v", got, err)
	}

	bump := r.commit("Release 0.4.0", map[string]string{VersionFile: "0.4.0\n"})
	if got, err := r.PullRequest(base, bump, squash); err != nil || got.Mode != Fast {
		t.Fatalf("squash-shaped description: %+v, %v", got, err)
	}
	got, err := r.PullRequest(base, bump, footer+"Release-Mode: full\r\n")
	if err != nil || !got.Release || got.Mode != Full || got.Version != "0.4.0" || got.Commit != bump {
		t.Fatalf("bump: %+v, %v", got, err)
	}
	for body, want := range map[string]string{
		footer:                       "missing",
		footer + "Release-Mode: now": "unknown",
		"T\n\nRelease-Mode: fast\nRelease-Mode: full": "conflicting",
	} {
		if _, err := r.PullRequest(base, bump, body); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("body %q: want %s error, got %v", body, want, err)
		}
	}

	lower := r.commit("Lower", map[string]string{VersionFile: "0.2.9\n"})
	if _, err := r.PullRequest(base, lower, "T\n\nRelease-Mode: fast"); err == nil || !strings.Contains(err.Error(), "decreases") {
		t.Fatalf("lower version: %v", err)
	}
	invalid := r.commit("Invalid", map[string]string{VersionFile: "v0.5.0\n"})
	if _, err := r.PullRequest(base, invalid, "T\n\nRelease-Mode: fast"); err == nil {
		t.Fatal("invalid version accepted")
	}
	r.git("tag", "v0.4.0", bump)
	if _, err := r.PullRequest(base, bump, "T\n\nRelease-Mode: fast"); err == nil || !strings.Contains(err.Error(), "already published") {
		t.Fatalf("published version: %v", err)
	}
}

func TestPush(t *testing.T) {
	r := newRepo(t)
	first := r.commit("Initial", nil)
	r.git("tag", "v0.3.0")
	introduced := r.commit("Record the current release", map[string]string{VersionFile: "0.3.0\n"})

	if got, err := r.Push(first, introduced); err != nil || got.Release {
		t.Fatalf("introducing VERSION: %+v, %v", got, err)
	}
	code := r.commit("Code\n\nRelease-Mode: full", nil)
	if got, err := r.Push(introduced, code); err != nil || got.Release || got.Mode != None {
		t.Fatalf("code-only push: %+v, %v", got, err)
	}

	fast := r.commit(squash, map[string]string{VersionFile: "0.4.0\n"})
	got, err := r.Push(code, fast)
	if err != nil || !got.Release || got.Mode != Fast || got.Version != "0.4.0" || got.Commit != fast {
		t.Fatalf("fast: %+v, %v", got, err)
	}

	// Several release commits in one push: any full wins, and the version is
	// the one at the pushed head.
	full := r.commit("Release 0.4.1\n\nRelease-Mode: full", map[string]string{VersionFile: "0.4.1\n"})
	again := r.commit("Release 0.4.2\n\nRelease-Mode: fast", map[string]string{VersionFile: "0.4.2\n"})
	got, err = r.Push(code, again)
	if err != nil || got.Mode != Full || got.Version != "0.4.2" {
		t.Fatalf("multiple: %+v, %v", got, err)
	}
	if got, err := r.Push(full, again); err != nil || got.Mode != Fast {
		t.Fatalf("last only: %+v, %v", got, err)
	}

	missing := r.commit("Release 0.5.0 without a declaration", map[string]string{VersionFile: "0.5.0\n"})
	if _, err := r.Push(again, missing); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing trailer: %v", err)
	}
	// A declared commit later in the push does not excuse an undeclared one.
	declared := r.commit("Release 0.5.1\n\nRelease-Mode: full", map[string]string{VersionFile: "0.5.1\n"})
	if _, err := r.Push(again, declared); err == nil {
		t.Fatal("undeclared commit in the range accepted")
	}
	r.git("tag", "v0.5.1")
	if _, err := r.Push(missing, declared); err == nil || !strings.Contains(err.Error(), "already published") {
		t.Fatalf("published version: %v", err)
	}

	// A new branch push (zero before) considers only the pushed head.
	r.git("checkout", "-q", "-b", "other", code)
	branch := r.commit("Release 0.6.0\n\nRelease-Mode: fast", map[string]string{VersionFile: "0.6.0\n"})
	if got, err := r.Push(strings.Repeat("0", 40), branch); err != nil || got.Mode != Fast || got.Version != "0.6.0" {
		t.Fatalf("zero before: %+v, %v", got, err)
	}
}

func TestDispatch(t *testing.T) {
	r := newRepo(t)
	head := r.commit("Release", map[string]string{VersionFile: "0.4.0\n"})
	for _, mode := range []string{"", "Fast", "quick", "fast,full"} {
		if _, err := r.Dispatch(head, mode); err == nil {
			t.Errorf("mode %q accepted", mode)
		}
	}
	got, err := r.Dispatch(head, "full")
	if err != nil || got.Mode != Full || got.Version != "0.4.0" || got.Commit != head {
		t.Fatalf("dispatch: %+v, %v", got, err)
	}
	if !strings.Contains(got.Outputs(), "release=true\nrelease_mode=full\nversion=0.4.0\ntag=v0.4.0\ncommit="+head) {
		t.Fatalf("outputs: %q", got.Outputs())
	}
	r.git("tag", "v0.4.0")
	if _, err := r.Dispatch(head, "fast"); err == nil {
		t.Fatal("published version accepted")
	}
}

func TestMain(m *testing.M) {
	if _, err := exec.LookPath("git"); err != nil {
		panic("git is required")
	}
	os.Exit(m.Run())
}
