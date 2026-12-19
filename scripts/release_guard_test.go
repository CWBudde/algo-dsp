// Package scripts holds no Go code of its own. It exists for this test of
// release-guard.sh, the release guard that every repository of the family
// carries a copy of.
//
// The test runs the script with every bash it finds. That matters on macOS,
// whose /bin/bash is version 3.2: the script once used a construct bash 3.2
// cannot parse, and nothing noticed because the copies were only ever run
// under bash 5.
package scripts

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const guardName = "release-guard.sh"

// guardPath returns the absolute path of the script under test.
func guardPath(t *testing.T) string {
	t.Helper()

	path, err := filepath.Abs(guardName)
	if err != nil {
		t.Fatalf("resolve %s: %v", guardName, err)
	}

	return path
}

// shells returns every distinct bash on this machine: the one on PATH and
// /bin/bash. On macOS the second one is bash 3.2.
func shells(t *testing.T) []string {
	t.Helper()

	var found []string

	seen := map[string]bool{}

	for _, candidate := range []string{"bash", "/bin/bash"} {
		path, err := exec.LookPath(candidate)
		if err != nil {
			continue
		}

		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || seen[resolved] {
			continue
		}

		seen[resolved] = true

		found = append(found, path)
	}

	if len(found) == 0 {
		t.Skip("no bash found")
	}

	return found
}

// run executes a command in dir and returns its standard output, its standard
// error and its exit code.
func run(t *testing.T, dir string, env []string, name string, args ...string) (string, string, int) {
	t.Helper()

	var stdout, stderr bytes.Buffer

	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	cmd.Env = append(os.Environ(), env...)

	err := cmd.Run()

	var exit *exec.ExitError

	switch {
	case err == nil:
		return stdout.String(), stderr.String(), 0
	case errors.As(err, &exit):
		return stdout.String(), stderr.String(), exit.ExitCode()
	default:
		t.Fatalf("run %s %v: %v", name, args, err)

		return "", "", -1
	}
}

// mustRun executes a command in dir and fails the test when it does not
// succeed.
func mustRun(t *testing.T, dir, name string, args ...string) {
	t.Helper()

	stdout, stderr, code := run(t, dir, nil, name, args...)
	if code != 0 {
		t.Fatalf("%s %v: exit %d\n%s%s", name, args, code, stdout, stderr)
	}
}

// writeFile writes content to dir/name.
func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()

	err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600)
	if err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// call sources the script and calls one of its functions in dir.
func call(t *testing.T, shell, dir string, env []string, function string, args ...string) (string, string, int) {
	t.Helper()

	argv := append([]string{"-c", `source "$1"; shift; "$@"`, "_", guardPath(t), function}, args...)

	return run(t, dir, env, shell, argv...)
}

func TestReleaseGuardParses(t *testing.T) {
	for _, shell := range shells(t) {
		t.Run(shell, func(t *testing.T) {
			_, stderr, code := run(t, ".", nil, shell, "-n", guardPath(t))
			if code != 0 {
				t.Fatalf("%s cannot parse %s:\n%s", shell, guardName, stderr)
			}
		})
	}
}

func TestReleaseGuardUsage(t *testing.T) {
	for _, shell := range shells(t) {
		t.Run(shell, func(t *testing.T) {
			_, stderr, code := run(t, t.TempDir(), nil, shell, guardPath(t))
			if code != 2 {
				t.Fatalf("exit code = %d, want 2", code)
			}

			for _, subcommand := range []string{"deps", "unreleased", "gate", "tag", "notes", "sync"} {
				if !strings.Contains(stderr, subcommand) {
					t.Errorf("usage does not name %q:\n%s", subcommand, stderr)
				}
			}
		})
	}
}

func TestReleaseGuardNotes(t *testing.T) {
	long := "## [v0.8.0]\n\n" + strings.Repeat("- entry\n", 60) + "\n## [v0.7.0]\n\n- old\n"

	tests := []struct {
		name      string
		changelog string
		version   string
		want      string
	}{
		{
			name: "keeps the subsections of the release",
			changelog: "# Changelog\n\n## [Unreleased]\n\n## [v0.8.0] - 2026-01-02\n\n" +
				"### Added\n\n- one\n\n### Fixed\n\n- two\n\n## [v0.7.0]\n\n- old\n",
			version: "v0.8.0",
			want:    "### Added\n\n- one\n\n### Fixed\n\n- two",
		},
		{
			name:      "runs to the end of the file for the last section",
			changelog: "## [v0.8.0]\n\n- new\n\n## [v0.7.0]\n\n### Added\n\n- old\n",
			version:   "v0.7.0",
			want:      "### Added\n\n- old",
		},
		{
			name:      "does not take a release candidate for the release",
			changelog: "## 0.8.0-rc1\n\n- candidate\n\n## 0.8.0\n\n- final\n",
			version:   "v0.8.0",
			want:      "- final",
		},
		{
			name:      "does not take a longer version for the release",
			changelog: "## 0.8.0.1\n\n- other\n\n## 0.8.0\n\n- final\n",
			version:   "v0.8.0",
			want:      "- final",
		},
		{
			name:      "matches the heading without regard to case",
			changelog: "## [V0.8.0]\n\n- shouted\n",
			version:   "v0.8.0",
			want:      "- shouted",
		},
		{
			name:      "accepts a version without the v",
			changelog: "## [v0.8.0]\n\n- plain\n",
			version:   "0.8.0",
			want:      "- plain",
		},
		{
			name: "handles version headings one level down",
			changelog: "## 2026\n\n### [v0.8.0]\n\n#### Added\n\n- deep\n\n" +
				"### [v0.7.0]\n\n- old\n\n## 2025\n",
			version: "v0.8.0",
			want:    "#### Added\n\n- deep",
		},
		{
			name:      "stops at a higher heading",
			changelog: "## 2026\n\n### [v0.8.0]\n\n- deep\n\n## 2025\n\n- other year\n",
			version:   "v0.8.0",
			want:      "- deep",
		},
		{
			name:      "stops at a level-one heading",
			changelog: "## [v0.8.0]\n\n- new\n\n# Older releases\n\n- unrelated\n",
			version:   "v0.8.0",
			want:      "- new",
		},
		{
			name: "does not take a comment in a code block for a heading",
			changelog: "## [v0.8.0]\n\n- new\n\n```sh\n# a comment\n## [v0.7.0]\n```\n\n- after\n\n" +
				"## [v0.7.0]\n\n- old\n",
			version: "v0.8.0",
			want:    "- new\n\n```sh\n# a comment\n## [v0.7.0]\n```\n\n- after",
		},
		{
			name:      "does not take a heading in a code block for the release",
			changelog: "## [v0.9.0]\n\n```md\n## [v0.8.0]\n\n- quoted\n```\n\n## [v0.8.0]\n\n- real\n",
			version:   "v0.8.0",
			want:      "- real",
		},
		{
			name: "keeps a shorter fence inside a longer one in the block",
			changelog: "## [v0.8.0]\n\n````md\n```sh\n# a comment\n```\n# still inside\n````\n\n- after\n\n" +
				"## [v0.7.0]\n\n- old\n",
			version: "v0.8.0",
			want:    "````md\n```sh\n# a comment\n```\n# still inside\n````\n\n- after",
		},
		{
			name: "keeps a backtick fence inside a tilde fence in the block",
			changelog: "## [v0.8.0]\n\n~~~md\n```\n# a comment\n~~~\n\n- after\n\n" +
				"## [v0.7.0]\n\n- old\n",
			version: "v0.8.0",
			want:    "~~~md\n```\n# a comment\n~~~\n\n- after",
		},
		{
			name: "sees an indented fence",
			changelog: "## [v0.8.0]\n\n- item\n\n  ```sh\n# a comment\n  ```\n\n- after\n\n" +
				"## [v0.7.0]\n\n- old\n",
			version: "v0.8.0",
			want:    "- item\n\n  ```sh\n# a comment\n  ```\n\n- after",
		},
		{
			name: "does not take a fence with text behind it for the end of the block",
			changelog: "## [v0.8.0]\n\n```sh\n``` not the end\n# a comment\n```\n\n- after\n\n" +
				"## [v0.7.0]\n\n- old\n",
			version: "v0.8.0",
			want:    "```sh\n``` not the end\n# a comment\n```\n\n- after",
		},
		{
			name: "reads a changelog with CRLF line endings",
			changelog: "## [v0.8.0]\r\n\r\n```sh\r\n# a comment\r\n```\r\n\r\n- after\r\n\r\n" +
				"## [v0.7.0]\r\n\r\n- old\r\n",
			version: "v0.8.0",
			want:    "```sh\r\n# a comment\r\n```\r\n\r\n- after",
		},
		{
			name:      "prints at most 40 lines",
			changelog: long,
			version:   "v0.8.0",
			want:      strings.TrimSpace(strings.Repeat("- entry\n", 39)),
		},
	}

	for _, shell := range shells(t) {
		for _, test := range tests {
			t.Run(shell+"/"+test.name, func(t *testing.T) {
				dir := t.TempDir()
				writeFile(t, dir, "CHANGELOG.md", test.changelog)

				stdout, stderr, code := run(t, dir, nil, shell, guardPath(t), "notes", test.version)
				if code != 0 {
					t.Fatalf("exit code = %d, want 0\n%s", code, stderr)
				}

				if got := strings.TrimSpace(stdout); got != test.want {
					t.Errorf("notes = %q, want %q", got, test.want)
				}
			})
		}
	}
}

func TestReleaseGuardNotesFailsWithoutNotes(t *testing.T) {
	tests := []struct {
		name      string
		changelog string
	}{
		{name: "no section for the version", changelog: "## [v0.7.0]\n\n- old\n"},
		{name: "an empty section", changelog: "## [v0.8.0]\n\n## [v0.7.0]\n\n- old\n"},
		{name: "no changelog", changelog: ""},
	}

	for _, shell := range shells(t) {
		for _, test := range tests {
			t.Run(shell+"/"+test.name, func(t *testing.T) {
				dir := t.TempDir()
				if test.changelog != "" {
					writeFile(t, dir, "CHANGELOG.md", test.changelog)
				}

				stdout, _, code := run(t, dir, nil, shell, guardPath(t), "notes", "v0.8.0")
				if code == 0 {
					t.Fatalf("exit code = 0, want a failure; output:\n%s", stdout)
				}
			})
		}
	}
}

func TestReleaseGuardUntaggedSections(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found")
	}

	changelog := "# Changelog\n\n## [Unreleased]\n\n" +
		"## [v0.3.0]\n\n- being released\n\n" +
		"## [v0.2.0] - 2026-02-01\n\n- written, never tagged\n\n" +
		"## [v0.1.5] — never tagged\n\n- known gap\n\n" +
		"## [v0.1.0]\n\n- tagged\n\n```md\n## [v0.0.9]\n\n- a quoted example, not a release\n```\n"

	for _, shell := range shells(t) {
		t.Run(shell, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "CHANGELOG.md", changelog)

			mustRun(t, dir, "git", "init", "--quiet")
			mustRun(t, dir, "git", "-c", "user.name=test", "-c", "user.email=test@example.com",
				"-c", "commit.gpgsign=false", "commit", "--quiet", "--allow-empty", "--message", "init")
			mustRun(t, dir, "git", "tag", "v0.1.0")

			stdout, stderr, code := call(t, shell, dir, nil, "untagged_sections", "v0.3.0")
			if code != 0 {
				t.Fatalf("exit code = %d, want 0\n%s", code, stderr)
			}

			if got := strings.Fields(stdout); len(got) != 1 || got[0] != "v0.2.0" {
				t.Errorf("untagged sections = %q, want [v0.2.0]", got)
			}
		})
	}
}

// TestReleaseGuardGateNeedsPushedBranch runs the gate on a default branch that
// origin does not have yet. There is nothing to compare HEAD with, and the gate
// must say so and refuse. Once the branch is pushed, the same tree passes. When
// the branch is then deleted on origin, the gate refuses again.
func TestReleaseGuardGateNeedsPushedBranch(t *testing.T) {
	for _, tool := range []string{"git", "curl", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not found", tool)
		}
	}

	for _, shell := range shells(t) {
		t.Run(shell, func(t *testing.T) {
			origin, dir := t.TempDir(), t.TempDir()
			mustRun(t, origin, "git", "init", "--quiet", "--bare")

			writeFile(t, dir, "go.mod", "module example.com/consumer\n\ngo 1.24\n")
			writeFile(t, dir, "CHANGELOG.md", "# Changelog\n\n## [v0.1.0]\n\n- first release\n")

			mustRun(t, dir, "git", "init", "--quiet")
			mustRun(t, dir, "git", "symbolic-ref", "HEAD", "refs/heads/main")
			mustRun(t, dir, "git", "remote", "add", "origin", origin)
			mustRun(t, dir, "git", "add", ".")
			mustRun(t, dir, "git", "-c", "user.name=test", "-c", "user.email=test@example.com",
				"-c", "commit.gpgsign=false", "commit", "--quiet", "--message", "init")

			env := []string{"RELEASE_GUARD_CANONICAL_URL=file://" + guardPath(t)}

			stdout, stderr, code := run(t, dir, env, shell, guardPath(t), "gate", "v0.1.0")
			if code == 0 || !strings.Contains(stdout, "origin/main does not exist") {
				t.Errorf("gate on an unpushed branch: exit %d, want a failure that names origin/main; output:\n%s%s",
					code, stdout, stderr)
			}

			mustRun(t, dir, "git", "push", "--quiet", "origin", "main")

			stdout, stderr, code = run(t, dir, env, shell, guardPath(t), "gate", "v0.1.0")
			if code != 0 || !strings.Contains(stdout, "in sync with origin/main") {
				t.Errorf("gate on the pushed branch: exit %d, want 0; output:\n%s%s", code, stdout, stderr)
			}

			// Delete the branch on the remote side only. The clone keeps its
			// origin/main, which must not count as the branch on origin.
			mustRun(t, origin, "git", "update-ref", "-d", "refs/heads/main")
			mustRun(t, dir, "git", "rev-parse", "--verify", "--quiet", "refs/remotes/origin/main")

			stdout, stderr, code = run(t, dir, env, shell, guardPath(t), "gate", "v0.1.0")
			if code == 0 || !strings.Contains(stdout, "origin/main does not exist") {
				t.Errorf("gate on a branch deleted on origin: exit %d, want a failure that names origin/main; output:\n%s%s",
					code, stdout, stderr)
			}
		})
	}
}

// TestReleaseGuardSync plays a repository whose copy of the script has drifted:
// the gate's check reports the difference, sync removes it.
func TestReleaseGuardSync(t *testing.T) {
	for _, tool := range []string{"curl", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not found", tool)
		}
	}

	canonical, err := os.ReadFile(guardPath(t))
	if err != nil {
		t.Fatalf("read %s: %v", guardName, err)
	}

	for _, shell := range shells(t) {
		t.Run(shell, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "go.mod", "module example.com/consumer\n\ngo 1.24\n")

			stale := filepath.Join(dir, guardName)

			err := os.WriteFile(stale, append(canonical, []byte("\n# drifted\n")...), 0o700)
			if err != nil {
				t.Fatalf("write the stale copy: %v", err)
			}

			env := []string{"RELEASE_GUARD_CANONICAL_URL=file://" + guardPath(t)}
			check := []string{"-c", `source "$1"; check_canonical`, "_", stale}

			stdout, stderr, code := run(t, dir, env, shell, check...)
			if code != 0 || !strings.Contains(stdout, "differs from the canonical copy") {
				t.Fatalf("check of the stale copy: exit %d, output:\n%s%s", code, stdout, stderr)
			}

			stdout, stderr, code = run(t, dir, env, shell, stale, "sync")
			if code != 0 {
				t.Fatalf("sync: exit %d, output:\n%s%s", code, stdout, stderr)
			}

			synced, err := os.ReadFile(stale)
			if err != nil {
				t.Fatalf("read the synced copy: %v", err)
			}

			if !bytes.Equal(synced, canonical) {
				t.Fatal("the synced copy differs from the canonical one")
			}

			info, err := os.Stat(stale)
			if err != nil {
				t.Fatalf("stat the synced copy: %v", err)
			}

			if info.Mode().Perm()&0o100 == 0 {
				t.Errorf("the synced copy is not executable: %v", info.Mode())
			}

			stdout, stderr, code = run(t, dir, env, shell, check...)
			if code != 0 || !strings.Contains(stdout, "matches the canonical copy") {
				t.Fatalf("check of the synced copy: exit %d, output:\n%s%s", code, stdout, stderr)
			}
		})
	}
}

// TestReleaseGuardSyncReportsFailure makes the directory of a drifted copy
// read-only, so the copy cannot be replaced. sync must then fail and leave the
// copy as it was, not report an update.
func TestReleaseGuardSyncReportsFailure(t *testing.T) {
	for _, tool := range []string{"curl", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not found", tool)
		}
	}

	if os.Geteuid() == 0 {
		t.Skip("root can write into a read-only directory")
	}

	canonical, err := os.ReadFile(guardPath(t))
	if err != nil {
		t.Fatalf("read %s: %v", guardName, err)
	}

	drifted := append(canonical, []byte("\n# drifted\n")...)

	for _, shell := range shells(t) {
		t.Run(shell, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "go.mod", "module example.com/consumer\n\ngo 1.24\n")

			stale := filepath.Join(dir, guardName)

			err := os.WriteFile(stale, drifted, 0o700)
			if err != nil {
				t.Fatalf("write the stale copy: %v", err)
			}

			err = os.Chmod(dir, 0o500)
			if err != nil {
				t.Fatalf("make the directory read-only: %v", err)
			}

			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

			env := []string{"RELEASE_GUARD_CANONICAL_URL=file://" + guardPath(t)}

			stdout, stderr, code := run(t, dir, env, shell, stale, "sync")
			if code == 0 {
				t.Fatalf("sync: exit 0, want a failure; output:\n%s%s", stdout, stderr)
			}

			if strings.Contains(stdout, "updated from the canonical copy") {
				t.Errorf("sync reports an update that did not happen:\n%s", stdout)
			}

			after, err := os.ReadFile(stale)
			if err != nil {
				t.Fatalf("read the copy: %v", err)
			}

			if !bytes.Equal(after, drifted) {
				t.Error("sync changed the copy although it reported a failure")
			}
		})
	}
}
