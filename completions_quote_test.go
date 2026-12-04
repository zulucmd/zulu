//nolint:testpackage // the quoting helpers are unexported
package zulu

import "testing"

// TestQuotePosix checks the word a bash or zsh script carries for a name. The
// escaped quote is a single quote closed, escaped and reopened.
func TestQuotePosix(t *testing.T) {
	tests := []struct {
		name     string
		given    string
		expected string
	}{
		{name: "plain", given: "root", expected: `'root'`},
		{name: "empty", given: "", expected: `''`},
		{name: "dash", given: "root-dash", expected: `'root-dash'`},
		{name: "space", given: "root cmd", expected: `'root cmd'`},
		{name: "quote", given: "root'cmd", expected: `'root'\''cmd'`},
		{name: "double quote", given: `root"cmd`, expected: `'root"cmd'`},
		{name: "dollar", given: "root$(id)", expected: `'root$(id)'`},
		{name: "backslash", given: `root\cmd`, expected: `'root\cmd'`},
		{name: "newline", given: "root\ncmd", expected: "'root\ncmd'"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := quotePosix(tt.given); got != tt.expected {
				t.Errorf("quotePosix(%q) = %s, want %s", tt.given, got, tt.expected)
			}
		})
	}
}

// TestQuoteFish checks the word a fish script carries for a name. Fish reads the
// backslash inside single quotes, so a name ending in one is escaped.
func TestQuoteFish(t *testing.T) {
	tests := []struct {
		name     string
		given    string
		expected string
	}{
		{name: "plain", given: "root", expected: `'root'`},
		{name: "empty", given: "", expected: `''`},
		{name: "quote", given: "root'cmd", expected: `'root\'cmd'`},
		{name: "backslash", given: `root\cmd`, expected: `'root\\cmd'`},
		{name: "trailing backslash", given: `root\`, expected: `'root\\'`},
		{name: "dollar", given: "root$(id)", expected: `'root$(id)'`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := quoteFish(tt.given); got != tt.expected {
				t.Errorf("quoteFish(%q) = %s, want %s", tt.given, got, tt.expected)
			}
		})
	}
}

// TestQuotePwsh checks the string a PowerShell script carries for a name.
func TestQuotePwsh(t *testing.T) {
	tests := []struct {
		name     string
		given    string
		expected string
	}{
		{name: "plain", given: "root", expected: `'root'`},
		{name: "quote", given: "root'cmd", expected: `'root''cmd'`},
		{name: "dollar", given: "root$(id)", expected: `'root$(id)'`},
		{name: "dash", given: "root-dash", expected: `'root-dash'`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := quotePwsh(tt.given); got != tt.expected {
				t.Errorf("quotePwsh(%q) = %s, want %s", tt.given, got, tt.expected)
			}
		})
	}
}

// TestCompletionIdentifier checks the stem every generated function and variable
// name is built from. Only characters a shell accepts in an identifier survive.
func TestCompletionIdentifier(t *testing.T) {
	tests := []struct {
		name     string
		given    string
		expected string
	}{
		{name: "plain", given: "root", expected: "root"},
		{name: "empty", given: "", expected: ""},
		{name: "underscore", given: "root_cmd", expected: "root_cmd"},
		{name: "leading digit", given: "1root", expected: "1root"},
		{name: "dash", given: "root-dash", expected: "root_dash"},
		{name: "colon", given: "root:cmd", expected: "root_cmd"},
		{name: "dot", given: "root.cmd", expected: "root_cmd"},
		{name: "space", given: "root cmd", expected: "root_cmd"},
		{name: "substitution", given: "root$(id)", expected: "root__id_"},
		{name: "quote", given: "root'cmd", expected: "root_cmd"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := completionIdentifierUnsafe.ReplaceAllString(tt.given, "_")
			if got != tt.expected {
				t.Errorf("identifier for %q = %q, want %q", tt.given, got, tt.expected)
			}
		})
	}
}
