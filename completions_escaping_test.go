package zulu_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/zulucmd/zulu/v2"
	"github.com/zulucmd/zulu/v2/internal/testutil"
)

// shellIdentifier is the only shape a generated function or variable name may
// take. Those names are derived from the command name and cannot be quoted, so
// a name outside this set breaks the script once completion runs.
var shellIdentifier = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// shellVersion finds the major version in what a shell prints for --version.
var shellVersion = regexp.MustCompile(`(\d+)\.`)

// shellCase generates a completion script and sources it in a real shell, then
// reports the functions the script defined and whether the name was registered.
type shellCase struct {
	shell string
	gen   func(cmd *zulu.Command, w *bytes.Buffer) error
	// args builds the shell command line around script, stateDir and name. It
	// sources script and prints one defined function name per line.
	args func(script, stateDir, name string) []string
	// registered is the trailing word of the "registered=" line the shell
	// prints when it stored a completion for the exact name, or "" when the
	// shell cannot report that.
	registered string
}

func completionShellCases() []shellCase {
	return []shellCase{
		{
			shell: "bash",
			gen: func(cmd *zulu.Command, w *bytes.Buffer) error {
				return cmd.GenBashCompletion(w, false)
			},
			// complete -p exits 0 only for a name it holds a specification for.
			args: func(script, _, name string) []string {
				return []string{"-c", `source "$1" && compgen -A function &&` +
					` { complete -p -- "$2" >/dev/null 2>&1; echo "registered=$?"; }`,
					"bash", script, name}
			},
			registered: "0",
		},
		{
			shell: "zsh",
			gen: func(cmd *zulu.Command, w *bytes.Buffer) error {
				return cmd.GenZshCompletion(w, false)
			},
			args: func(script, stateDir, name string) []string {
				// compdef only exists once compinit has run, and compinit itself
				// autoloads every completion on fpath, so only functions that
				// appear after sourcing are reported.
				return []string{
					"-c",
					`autoload -Uz compinit && compinit -u -d "$2" && typeset -A __known` +
						` && for __f in ${(k)functions}; do __known[$__f]=1; done` +
						` && source "$1" && for __f in ${(k)functions}; do` +
						` (( ${+__known[$__f]} )) || print -r -- $__f; done` +
						` && print -r -- "registered=${+_comps[$3]}"`,
					"zsh",
					script,
					filepath.Join(stateDir, "zcompdump"),
					name,
				}
			},
			registered: "1",
		},
		{
			shell: "fish",
			gen: func(cmd *zulu.Command, w *bytes.Buffer) error {
				return cmd.GenFishCompletion(w, false)
			},
			args: func(script, _, _ string) []string {
				// fish ships functions of its own, so only functions that appear
				// after sourcing are reported.
				return []string{"-c", `set -l known (functions -a)` +
					`; source $argv[1]` +
					`; for f in (functions -a)` +
					`; if not contains -- $f $known; echo $f; end; end`, script}
			},
		},
	}
}

// hostileCommand is one command name to generate a script for.
type hostileCommand struct {
	label string
	use   string
	// shellNote skips the case for a shell that refuses the name whatever the
	// quoting does.
	shellNote map[string]string
	// unbindable names a shell that parses the name differently, so it cannot
	// bind it. The safety of the script is still checked there.
	unbindable map[string]string
}

// hostileCommandNames returns the names to cover, plus the path of the canary
// file that none of them may create.
//
// A space is missing on purpose: Command.Name() cuts Use at the first space, so
// a tab is the reachable word-splitting character.
func hostileCommandNames(canary string) []hostileCommand {
	return []hostileCommand{
		{label: "plain", use: "zulu"},
		{label: "underscore", use: "zulu_cli"},
		{label: "hyphen", use: "zulu-cli"},
		{label: "leading-hyphen", use: "-zulu"},
		{label: "dot", use: "zulu.cli"},
		{label: "colon", use: "zulu:cli"},
		{label: "tab", use: "zulu\tcli", unbindable: map[string]string{
			"zsh": "compinit splits the #compdef line on whitespace, so a tab in a name binds two names",
		}},
		{label: "leading-digit", use: "1zulu"},
		{label: "shell-keyword", use: "if"},
		{label: "empty", use: ""},
		{label: "dollar", use: "zulu$HOME"},
		{label: "command-substitution", use: "zulu$(touch " + canary + ")"},
		{label: "backtick", use: "zulu`touch " + canary + "`"},
		{label: "semicolon", use: "zulu;touch " + canary + ";"},
		{label: "pipe", use: "zulu|touch " + canary},
		{label: "and", use: "zulu&&touch " + canary},
		{label: "single-quote", use: "zulu';touch " + canary + ";'"},
		{label: "double-quote", use: `zulu"$(touch ` + canary + `)"`},
		{label: "backslash", use: `zulu\cli`},
		{label: "trailing-backslash", use: `zulu\`},
		{label: "glob", use: "zulu*[a]?"},
		{label: "tilde", use: "zulu~root"},
		{label: "equals", use: "zulu=cli", unbindable: map[string]string{
			"zsh": "compdef reads name=service, so the entry is stored under the name before the equals sign",
		}},
		{label: "newline", use: "zulu\ncli"},
		{label: "newline-breakout", use: "zulu\ntouch " + canary},
	}
}

// TestCompletionScriptSourcing proves that a script generated for a hostile
// command name can be sourced in the real shell: no shell error, no command run
// from the name, and every function the script defined carries a name the shell
// accepts as an identifier.
//
// The shells available depend on the host, so each one is skipped when absent.
// Every case starts a shell process, so the short mode skips the whole test.
func TestCompletionScriptSourcing(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a shell process per case")
	}

	for _, shell := range completionShellCases() {
		t.Run(shell.shell, func(t *testing.T) {
			shellPath, err := exec.LookPath(shell.shell)
			if err != nil {
				t.Skipf("%s is not installed", shell.shell)
			}

			dir := t.TempDir()
			canary := filepath.Join(dir, "canary")
			major := shellMajorVersion(t, shellPath)

			for _, command := range hostileCommandNames(canary) {
				t.Run(command.label, func(t *testing.T) {
					runCase(t, shell, shellPath, dir, canary, command, major)
				})
			}
		})
	}
}

// runCase skips the cases the shell refuses, then sources the script and checks
// it. bindable is false where the shell parses the name differently and so
// cannot hold it, which drops the registration check alone.
func runCase(t *testing.T, shell shellCase, shellPath, dir, canary string, command hostileCommand, major int) {
	t.Helper()

	if note, ok := command.shellNote[shell.shell]; ok {
		t.Skipf("%s: %s", shell.shell, note)
	}

	// The escaped form is what fish before 4 rejects, so a name that ends in a
	// backslash cannot register there.
	if shell.shell == "fish" && major < 4 && strings.HasSuffix(command.use, `\`) {
		t.Skipf("fish %d rejects the escaped name", major)
	}

	bindable := true
	if note, ok := command.unbindable[shell.shell]; ok {
		t.Logf("%s cannot bind this name: %s", shell.shell, note)

		bindable = false
	}

	sourceCompletionScript(t, shell, shellPath, dir, canary, command, bindable)
}

// sourceCompletionScript writes the script for command, sources it in shell,
// and checks what the shell reported.
func sourceCompletionScript(
	t *testing.T, shell shellCase, shellPath, dir, canary string,
	command hostileCommand, bindable bool,
) {
	t.Helper()
	_ = os.Remove(canary)

	name := command.use
	script := filepath.Join(dir, command.label+".completion")
	rootCmd := &zulu.Command{Use: name, Args: zulu.NoArgs, RunE: noopRun}

	buf := new(bytes.Buffer)
	testutil.AssertNil(t, shell.gen(rootCmd, buf))
	testutil.AssertNil(t, os.WriteFile(script, buf.Bytes(), 0o600))

	// The shell should hold the command's name, with the line breaks a comment
	// line cannot carry replaced by spaces.
	registered := strings.NewReplacer("\n", " ", "\r", " ").Replace(rootCmd.Name())

	var stdout, stderr bytes.Buffer
	cmd := exec.Command(shellPath, shell.args(script, dir, registered)...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	// With a program of that name on PATH, the fish script also runs the branch
	// that asks the program for completions.
	if stub := stubPath(dir, name); stub != "" {
		testutil.AssertNil(t, os.WriteFile(stub, []byte("#!/bin/sh\nexit 1\n"), 0o700))
		cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	}

	if err := cmd.Run(); err != nil {
		t.Fatalf("sourcing the script for %q failed: %v\n%s", name, err, stderr.String())
	}
	testutil.AssertEqualf(t, "", stderr.String(), "sourcing the script for %q wrote to stderr", name)

	if _, err := os.Stat(canary); err == nil {
		t.Fatalf("sourcing the script for %q ran a command embedded in the name", name)
	}

	lines := strings.Fields(stdout.String())
	functions := make([]string, 0, len(lines))
	sawRegistered := false
	for _, line := range lines {
		if after, ok := strings.CutPrefix(line, "registered="); ok {
			sawRegistered = true
			if bindable {
				testutil.AssertEqualf(t, shell.registered, after,
					"the script for %q did not register the name", name)
			}

			continue
		}

		functions = append(functions, line)
	}

	// Without the marker the check above would pass by never running.
	if shell.registered != "" && bindable {
		testutil.AssertEqualf(t, true, sawRegistered,
			"the shell did not report which name the script for %q registered", name)
	}

	assertShellIdentifiers(t, name, functions)
}

// assertShellIdentifiers checks that the functions a script defined all carry a
// name the shell accepts as an identifier.
func assertShellIdentifiers(t *testing.T, name string, functions []string) {
	t.Helper()

	if len(functions) == 0 {
		t.Fatalf("the script for %q defined no functions", name)
	}

	for _, function := range functions {
		if !shellIdentifier.MatchString(function) {
			t.Errorf("the script for %q defined %q, which is not a shell identifier", name, function)
		}
	}
}

// shellMajorVersion returns the major version the shell reports.
func shellMajorVersion(t *testing.T, shellPath string) int {
	t.Helper()

	out, err := exec.Command(shellPath, "--version").Output()
	testutil.AssertNilf(t, err, "reading the version of %s", shellPath)

	match := shellVersion.FindStringSubmatch(string(out))
	if match == nil {
		t.Fatalf("%s reported no version in %q", shellPath, out)
	}

	major, err := strconv.Atoi(match[1])
	testutil.AssertNilf(t, err, "reading the major version of %s", shellPath)

	return major
}

// stubPath returns where to put a stub program for name, or "" when the name
// cannot be a file name.
func stubPath(dir, name string) string {
	if name == "" || strings.ContainsAny(name, "/\n") {
		return ""
	}

	return filepath.Join(dir, name)
}
