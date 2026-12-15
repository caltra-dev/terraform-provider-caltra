// Package release resolves whether a change publishes a provider version and
// how that release is verified. It is the only parser of Release-Mode declarations.
package release

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// VersionFile is the release trigger: a change that increases it publishes
// the provider version it names.
const VersionFile = "VERSION"

// Mode says how a release is verified before publication.
type Mode string

const (
	// None means the change publishes nothing.
	None Mode = "none"
	// Fast publishes after the passed pull request checks.
	Fast Mode = "fast"
	// Full runs the full suite against the built release artifacts first.
	Full Mode = "full"
)

// Result is the resolver's typed output.
type Result struct {
	Release bool
	Mode    Mode
	Version string
	Commit  string
}

// Tag is the Git tag of the release.
func (r Result) Tag() string { return "v" + r.Version }

// Outputs renders the result as GitHub Actions step outputs.
func (r Result) Outputs() string {
	var b strings.Builder
	fmt.Fprintf(&b, "release=%t\n", r.Release)
	fmt.Fprintf(&b, "release_mode=%s\n", r.Mode)
	if r.Release {
		fmt.Fprintf(&b, "version=%s\ntag=%s\ncommit=%s\n", r.Version, r.Tag(), r.Commit)
	}
	return b.String()
}

// Git runs git commands in one repository.
type Git struct{ Dir string }

func (g Git) run(stdin string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = g.Dir
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// modeLine is the declaration prefix. Only a line that starts with it counts;
// it may appear anywhere in the message, so footers that GitHub appends to a
// squash commit (such as "---------" and Co-authored-by lines) do not hide it.
const modeLine = "Release-Mode:"

// ParseMode reads the Release-Mode declaration of a commit message or pull
// request description. A missing, unknown or conflicting declaration is an
// error.
func ParseMode(message string) (Mode, error) {
	var found []Mode
	for _, line := range strings.Split(message, "\n") {
		line = strings.TrimRight(line, "\r")
		value, ok := strings.CutPrefix(line, modeLine)
		if !ok {
			continue
		}
		switch mode := Mode(strings.TrimSpace(value)); mode {
		case Fast, Full:
			found = append(found, mode)
		default:
			return "", fmt.Errorf("unknown Release-Mode %q: use fast or full", strings.TrimSpace(value))
		}
	}
	if len(found) == 0 {
		return "", errors.New("missing Release-Mode declaration: add a line that starts with \"Release-Mode: fast\" or \"Release-Mode: full\"")
	}
	for _, mode := range found[1:] {
		if mode != found[0] {
			return "", errors.New("conflicting Release-Mode declarations: declare exactly one of fast or full")
		}
	}
	return found[0], nil
}

var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// ParseVersion validates a MAJOR.MINOR.PATCH version.
func ParseVersion(s string) ([3]int, error) {
	m := versionPattern.FindStringSubmatch(s)
	if m == nil {
		return [3]int{}, fmt.Errorf("invalid %s %q: want MAJOR.MINOR.PATCH", VersionFile, s)
	}
	var v [3]int
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, nil
}

func compare(a, b [3]int) int {
	for i := range a {
		if a[i] != b[i] {
			return a[i] - b[i]
		}
	}
	return 0
}

// version reads VERSION at a revision; ok is false when the file is absent.
func (g Git) version(rev string) (version string, ok bool, err error) {
	if _, err := g.run("", "cat-file", "-e", rev+":"+VersionFile); err != nil {
		return "", false, nil
	}
	out, err := g.run("", "show", rev+":"+VersionFile)
	if err != nil {
		return "", false, err
	}
	version = strings.TrimSpace(out)
	if _, err := ParseVersion(version); err != nil {
		return "", false, fmt.Errorf("%s at %s: %w", VersionFile, rev, err)
	}
	return version, true, nil
}

// latestTag returns the highest published vMAJOR.MINOR.PATCH tag, if any.
func (g Git) latestTag() (string, bool, error) {
	out, err := g.run("", "tag", "--list", "v*")
	if err != nil {
		return "", false, err
	}
	var best string
	var bestVersion [3]int
	for _, tag := range strings.Fields(out) {
		v, err := ParseVersion(strings.TrimPrefix(tag, "v"))
		if err == nil && (best == "" || compare(v, bestVersion) > 0) {
			best, bestVersion = tag[1:], v
		}
	}
	return best, best != "", nil
}

// triggers reports whether moving from base to head publishes a version. When
// base has no VERSION file, the latest published tag is the previous version,
// so introducing the file at the current release publishes nothing. A lower
// version is an error.
func (g Git) triggers(base, head string) (bool, string, error) {
	next, ok, err := g.version(head)
	if err != nil || !ok {
		return false, "", err
	}
	prev, ok, err := g.version(base)
	if err == nil && !ok {
		prev, ok, err = g.latestTag()
	}
	if err != nil || !ok || prev == next {
		return false, next, err
	}
	p, _ := ParseVersion(prev)
	n, _ := ParseVersion(next)
	if compare(n, p) < 0 {
		return false, "", fmt.Errorf("%s decreases from %s to %s", VersionFile, prev, next)
	}
	return true, next, nil
}

func (g Git) unpublished(version string) error {
	if _, err := g.run("", "rev-parse", "-q", "--verify", "refs/tags/v"+version); err == nil {
		return fmt.Errorf("v%s is already published: increase %s", version, VersionFile)
	}
	return nil
}

func (g Git) commit(rev string) (string, error) {
	out, err := g.run("", "rev-parse", "--verify", rev+"^{commit}")
	return strings.TrimSpace(out), err
}

// PullRequest checks a pull request: when merging head into base changes the
// release version, the description must declare the release mode.
func (g Git) PullRequest(base, head, description string) (Result, error) {
	trigger, version, err := g.triggers(base, head)
	if err != nil || !trigger {
		return Result{Mode: None}, err
	}
	if err := g.unpublished(version); err != nil {
		return Result{}, err
	}
	mode, err := ParseMode(description)
	if err != nil {
		return Result{}, fmt.Errorf("this pull request changes %s to %s: %w", VersionFile, version, err)
	}
	commit, err := g.commit(head)
	return Result{Release: true, Mode: mode, Version: version, Commit: commit}, err
}

// Push resolves a push to main. Every commit in before..after that changes the
// release version must carry a Release-Mode line; any full wins.
func (g Git) Push(before, after string) (Result, error) {
	after, err := g.commit(after)
	if err != nil {
		return Result{}, err
	}
	rangeArgs := []string{"rev-list", "--reverse", after}
	if strings.Trim(before, "0") != "" {
		rangeArgs = append(rangeArgs, "^"+before)
	} else {
		rangeArgs = append(rangeArgs, "--max-count=1")
	}
	out, err := g.run("", rangeArgs...)
	if err != nil {
		return Result{}, err
	}
	result := Result{Mode: None}
	for _, commit := range strings.Fields(out) {
		parent := commit + "^"
		if _, err := g.run("", "rev-parse", "-q", "--verify", parent); err != nil {
			continue
		}
		trigger, _, err := g.triggers(parent, commit)
		if err != nil {
			return Result{}, fmt.Errorf("commit %s: %w", commit, err)
		}
		if !trigger {
			continue
		}
		message, err := g.run("", "log", "-1", "--format=%B", commit)
		if err != nil {
			return Result{}, err
		}
		mode, err := ParseMode(message)
		if err != nil {
			return Result{}, fmt.Errorf("commit %s changes %s: %w", commit, VersionFile, err)
		}
		if result.Mode != Full {
			result.Mode = mode
		}
		result.Release = true
	}
	if !result.Release {
		return result, nil
	}
	version, ok, err := g.version(after)
	if err != nil {
		return Result{}, err
	}
	if !ok {
		return Result{}, fmt.Errorf("%s is missing at %s", VersionFile, after)
	}
	result.Version, result.Commit = version, after
	return result, g.unpublished(version)
}

// Dispatch resolves a manual release of the version at head. The mode has no
// default.
func (g Git) Dispatch(head, mode string) (Result, error) {
	m := Mode(strings.TrimSpace(mode))
	if m != Fast && m != Full {
		return Result{}, fmt.Errorf("release_mode %q: use fast or full", mode)
	}
	commit, err := g.commit(head)
	if err != nil {
		return Result{}, err
	}
	version, ok, err := g.version(commit)
	if err != nil {
		return Result{}, err
	}
	if !ok {
		return Result{}, fmt.Errorf("%s is missing at %s", VersionFile, commit)
	}
	return Result{Release: true, Mode: m, Version: version, Commit: commit}, g.unpublished(version)
}
