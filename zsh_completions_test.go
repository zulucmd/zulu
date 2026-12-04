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
// binds the command name from the #compdef line. Sourcing the script never
// exercises that line, because it is a comment to the shell.
func TestZshCompletionScriptBindsCompdef(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a shell process per case")
	}

	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh is not installed")
	}

	for _, name := range []string{"root", "root-dash", "root.dot"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()

			rootCmd := &zulu.Command{Use: name, Args: zulu.NoArgs, RunE: noopRun}
			buf := new(bytes.Buffer)
			testutil.AssertNil(t, rootCmd.GenZshCompletion(buf, false))

			// compinit only reads files whose name starts with an underscore.
			file := filepath.Join(dir, "_"+strings.Map(identifierRune, name))
			testutil.AssertNil(t, os.WriteFile(file, buf.Bytes(), 0o600))

			args := []string{
				"-c",
				`fpath=("$1" $fpath); autoload -Uz compinit;` +
					` compinit -u -d "$1/zdump" && print -r -- ${_comps[$2]:-none}`,
				"zsh", dir, rootCmd.Name(),
			}

			out, err := exec.Command(zsh, args...).Output()
			testutil.AssertNilf(t, err, "compinit over %q", name)
			testutil.AssertEqualf(t, "_"+strings.Map(identifierRune, name), string(out)[:len(string(out))-1],
				"compinit bound no completion for %q", name)
		})
	}
}

// identifierRune maps a byte outside the identifier set to the underscore the
// script uses.
func identifierRune(r rune) rune {
	if r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
		return r
	}

	return '_'
}
