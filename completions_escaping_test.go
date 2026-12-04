package zulu_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/zulucmd/zulu/v2"
	"github.com/zulucmd/zulu/v2/internal/testutil"
)

// shellIdentifier is the only shape a generated function or variable name may
// take. Those names are derived from the command name and cannot be quoted, so
// a name outside this set breaks the script once completion runs.
var shellIdentifier = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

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

			for _, command := range hostileCommandNames(canary) {
				t.Run(command.label, func(t *testing.T) {
					runCase(t, shell, shellPath, dir, canary, command)
				})
			}
		})
	}
}

// runCase sources the script and checks it. bindable is false where the shell
// parses the name differently and so cannot hold it, which drops the
// registration check alone.
func runCase(t *testing.T, shell shellCase, shellPath, dir, canary string, command hostileCommand) {
	t.Helper()

	bindable := true
	if note, ok := command.unbindable[shell.shell]; ok {
		t.Logf("%s cannot bind this name: %s", shell.shell, note)

		bindable = false
	}

	sourceCompletionScript(t, shell, shellPath, dir, canary, command, bindable)
}

// sourceCompletionScript writes the script for command, sources it in shell,
// and checks what the shell reported. A fish that refuses a name ending in a
// backslash skips the case, since no quoting reaches it.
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

	if _, err := os.Stat(canary); err == nil {
		t.Fatalf("sourcing the script for %q ran a command embedded in the name", name)
	}

	functions, registeredTo := splitReport(stdout.String())
	assertShellIdentifiers(t, name, functions)

	// A shell that refuses the name still has to leave it inert, so the checks
	// above run first. The script carries the command's name, not Use.
	checkRefusal(t, shell, rootCmd.Name(), stderr.String())
	testutil.AssertEqualf(t, "", stderr.String(), "sourcing the script for %q wrote to stderr", name)

	// Without the marker the check below would pass by never running.
	if shell.registered != "" && bindable {
		testutil.AssertEqualf(t, shell.registered, registeredTo,
			"the script for %q did not register the name", name)
	}
}

// splitReport separates the function names a shell printed from the value of
// its "registered=" line, which is empty when the shell printed no line. It
// splits on newlines only, so a name carrying a space is one token and fails the
// identifier check rather than passing as two.
func splitReport(stdout string) (functions []string, registered string) {
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		if line == "" {
			continue
		}

		if after, ok := strings.CutPrefix(line, "registered="); ok {
			registered = after

			continue
		}

		functions = append(functions, line)
	}

	// A shell that prints no marker leaves registered empty, so the caller's
	// expectation of "0" or "1" fails rather than passing by default.
	return functions, registered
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

// checkRefusal skips the case when fish refused the name itself. Fish versions
// differ on which names they reject, so the test asks what happened rather than
// guessing a version.
func checkRefusal(t *testing.T, shell shellCase, name, stderr string) {
	t.Helper()

	if shell.shell == "fish" && strings.HasSuffix(name, `\`) && refusedName(stderr) {
		t.Skipf("fish refused the name: %s", stderr)
	}
}

// refusedName reports whether stderr holds a refusal of the command name and
// nothing else. Silence is not a refusal.
func refusedName(stderr string) bool {
	refused := false

	for _, line := range strings.Split(strings.TrimSpace(stderr), "\n") {
		if line == "" {
			continue
		}

		if !strings.HasPrefix(line, "complete: Invalid token") {
			return false
		}

		refused = true
	}

	return refused
}

// stubPath returns where to put a stub program for name, or "" when the name
// cannot be a file name.
func stubPath(dir, name string) string {
	if name == "" || strings.ContainsAny(name, "/\n") {
		return ""
	}

	return filepath.Join(dir, name)
}
