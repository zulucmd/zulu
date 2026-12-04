package zulu_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zulucmd/zulu/v2"
	"github.com/zulucmd/zulu/v2/internal/testutil"
)

func TestZshCompletionScriptCompdef(t *testing.T) {
	rootCmd := &zulu.Command{Use: "root-dash", Args: zulu.NoArgs, RunE: noopRun}

	buf := new(bytes.Buffer)
	testutil.AssertNil(t, rootCmd.GenZshCompletion(buf, false))
	output := buf.String()

	// Function names have their '-' replaced, the command name keeps it.
	testutil.AssertContains(t, output, "compdef _root_dash 'root-dash'")
	testutil.AssertNotContains(t, output, "compdef _root-dash root-dash")
}

// TestZshCompletionScriptBindsCompdef installs the generated script the way zsh
// does, by putting it on fpath for compinit to read, and checks that compinit
// binds the command name from the #compdef line. Sourcing a script never reaches
// that line, because it is a comment to the shell, so this is the only test that
// covers the name going through compinit's own parsing. compinit rescans fpath
// on every run, so the table stays small and the templates keep the name on one
// line for every other case.
func TestZshCompletionScriptBindsCompdef(t *testing.T) {
	if testing.Short() {
		t.Skip("runs compinit over a generated script per case")
	}

	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh is not installed")
	}

	for _, command := range []hostileCommand{
		{label: "plain", use: "root"},
		{label: "dot", use: "root.dot"},
		{label: "hyphen", use: "root-dash"},
		{label: "substitution", use: "root$(touch CANARY)"},
	} {
		t.Run(command.label, func(t *testing.T) {
			assertCompinitBinding(t, zsh, command)
		})
	}
}

// assertCompinitBinding writes one generated script into a fresh fpath, runs
// compinit over it, and reports whether compinit bound the command name.
func assertCompinitBinding(t *testing.T, zsh string, command hostileCommand) {
	t.Helper()

	dir := t.TempDir()
	fpath := filepath.Join(dir, "fpath")
	testutil.AssertNil(t, os.Mkdir(fpath, 0o750))

	canary := filepath.Join(dir, "canary")
	use := strings.ReplaceAll(command.use, "CANARY", canary)

	rootCmd := &zulu.Command{Use: use, Args: zulu.NoArgs, RunE: noopRun}

	buf := new(bytes.Buffer)
	testutil.AssertNil(t, rootCmd.GenZshCompletion(buf, false))

	// compinit only reads files whose name starts with an underscore. The file
	// name is irrelevant here, since #compdef carries the command name.
	script := filepath.Join(fpath, "_"+strings.Map(identifierRune, command.label))
	testutil.AssertNil(t, os.WriteFile(script, buf.Bytes(), 0o600))

	args := []string{
		"-c",
		`fpath=("$1" $fpath); autoload -Uz compinit;` +
			` compinit -u -d "$2" && print -r -- "bound=${+_comps[$3]}"`,
		"zsh", fpath, filepath.Join(dir, "zcompdump"), rootCmd.Name(),
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.Command(zsh, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		t.Fatalf("compinit over the script for %q failed: %v\n%s", use, err, stderr.String())
	}
	testutil.AssertEqualf(t, "", stderr.String(), "compinit over %q wrote to stderr", use)

	if _, err := os.Stat(canary); err == nil {
		t.Fatalf("compinit ran a command embedded in the name %q", use)
	}

	testutil.AssertEqualf(t, "bound=1\n", stdout.String(),
		"compinit bound nothing for %q", rootCmd.Name())
}

// identifierRune maps a rune outside the identifier set to the underscore the
// generated script uses.
func identifierRune(r rune) rune {
	if r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
		return r
	}

	return '_'
}
