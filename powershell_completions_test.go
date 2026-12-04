package zulu_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/zulucmd/zulu/v2"
	"github.com/zulucmd/zulu/v2/internal/testutil"
)

func TestPwshCompletionScriptConstrainedMode(t *testing.T) {
	rootCmd := &zulu.Command{Use: "root", Args: zulu.NoArgs, RunE: noopRun}

	buf := new(bytes.Buffer)
	testutil.AssertNil(t, rootCmd.GenPowershellCompletion(buf, false))
	output := buf.String()

	// CompletionResult is not allowed in PowerShell constrained mode; results
	// fall back to strings, and PSCustomObject is used because Sort-Object
	// cannot convert hashtables there.
	testutil.AssertContains(t, output, "New-Object -TypeName PSCustomObject -Property @{")
	testutil.AssertEqual(t, 4, strings.Count(output, `$ExecutionContext.SessionState.LanguageMode -eq "FullLanguage"`))
}

// TestPwshCompletionScriptRegistersCommandName pins the name the completer is
// registered for: the real command name, not the identifier the function names
// are built from.
func TestPwshCompletionScriptRegistersCommandName(t *testing.T) {
	tests := []struct {
		name     string
		use      string
		expected string
	}{
		{name: "plain", use: "root", expected: "-CommandName 'root'"},
		{name: "hyphen", use: "root-dash", expected: "-CommandName 'root-dash'"},
		{name: "dot", use: "root.dot", expected: "-CommandName 'root.dot'"},
		{name: "quote", use: "root'quote", expected: "-CommandName 'root''quote'"},
		{name: "substitution", use: "root$(id)", expected: "-CommandName 'root$(id)'"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rootCmd := &zulu.Command{Use: tt.use, Args: zulu.NoArgs, RunE: noopRun}
			buf := new(bytes.Buffer)
			testutil.AssertNil(t, rootCmd.GenPowershellCompletion(buf, false))

			testutil.AssertContains(t, buf.String(), "Register-ArgumentCompleter "+tt.expected)
		})
	}
}
