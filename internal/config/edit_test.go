package config

import (
	"slices"
	"strings"
	"testing"
)

func TestEditChangesOnlyTheValuesItIsAskedTo(t *testing.T) {
	const address = "127.0.0.1:7341"
	cases := map[string]struct {
		text     string
		changes  Changes
		expected string
	}{
		"a one line list with a comment": {
			text:     "repositories = [\"a/one\"]  # mine\n",
			changes:  Changes{Repositories: []string{"b/two", "b/three"}},
			expected: "repositories = [\"b/two\", \"b/three\", \"a/one\"]  # mine\n",
		},
		"an empty list": {
			text:     "repositories = []\n",
			changes:  Changes{Repositories: []string{"b/two"}},
			expected: "repositories = [\"b/two\"]\n",
		},
		"a list over several lines with comments": {
			text:     "repositories = [ # mine\n    \"a/one\", # first\n    # \"a/two\",\n]\nimages = \"off\"\n",
			changes:  Changes{Repositories: []string{"b/two", "~/git/three"}},
			expected: "repositories = [ # mine\n    \"b/two\",\n    \"~/git/three\",\n    \"a/one\", # first\n    # \"a/two\",\n]\nimages = \"off\"\n",
		},
		"a list that starts on the line of its bracket": {
			text:     "repositories = [\"a/one\",\n  \"a/two\"]\n",
			changes:  Changes{Repositories: []string{"b/two"}},
			expected: "repositories = [\n  \"b/two\",\n  \"a/one\",\n  \"a/two\"]\n",
		},
		"entries that are tables": {
			text:     "repositories = [\n  { path = \"~/work/billing\", remote = \"company\" },\n]\n",
			changes:  Changes{Repositories: []string{"b/two"}},
			expected: "repositories = [\n  \"b/two\",\n  { path = \"~/work/billing\", remote = \"company\" },\n]\n",
		},
		"the placeholder alone": {
			text:     "repositories = [\"your-organization/your-repository\"] # change me\n",
			changes:  Changes{Repositories: []string{"b/two"}},
			expected: "repositories = [\"b/two\"] # change me\n",
		},
		"the placeholder with nothing to add": {
			text:     "repositories = [\"your-organization/your-repository\"]\n",
			changes:  Changes{},
			expected: "repositories = []\n",
		},
		"missing keys": {
			text:     "# notes\n[editor]\nname = \"Editor\"\n",
			changes:  Changes{Plugins: []string{"pull_requests"}, Repositories: []string{"b/two"}},
			expected: "plugins = [\"pull_requests\"]\nrepositories = [\"b/two\"]\n# notes\n[editor]\nname = \"Editor\"\n",
		},
		"plugins over several lines": {
			text:     "plugins = [\n  \"pull_requests\",\n  \"a#b\",\n] # shown\n",
			changes:  Changes{Plugins: []string{}},
			expected: "plugins = [] # shown\n",
		},
		"a multi-line string that looks like the key": {
			text:     "images = \"off\"\n[operator]\ninstructions = \"\"\"\nplugins = [\"x\"]\n[mcp]\n\"\"\"\n",
			changes:  Changes{Plugins: []string{"operator"}, MCPAddress: address},
			expected: "plugins = [\"operator\"]\nimages = \"off\"\n[operator]\ninstructions = \"\"\"\nplugins = [\"x\"]\n[mcp]\n\"\"\"\n\n[mcp]\naddress = \"127.0.0.1:7341\"\n",
		},
		"an address that is set": {
			text:     "[mcp]\naddress = \"\" # off\n",
			changes:  Changes{MCPAddress: address},
			expected: "[mcp]\naddress = \"127.0.0.1:7341\" # off\n",
		},
		"an mcp table without an address": {
			text:     "[mcp]",
			changes:  Changes{MCPAddress: address},
			expected: "[mcp]\naddress = \"127.0.0.1:7341\"\n",
		},
		"an mcp table that is commented out": {
			text:     "# [mcp]\n# address = \"127.0.0.1:7341\"\n",
			changes:  Changes{MCPAddress: address},
			expected: "# [mcp]\n# address = \"127.0.0.1:7341\"\n\n[mcp]\naddress = \"127.0.0.1:7341\"\n",
		},
		"text that needs quoting": {
			text:     "repositories = []\n",
			changes:  Changes{Repositories: []string{`/a "quoted" \ directory`}},
			expected: "repositories = [\"/a \\\"quoted\\\" \\\\ directory\"]\n",
		},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			edited, err := Edit(test.text, test.changes)

			if err != nil || edited != test.expected {
				t.Fatalf("error = %v, edited:\n%q\nexpected:\n%q", err, edited, test.expected)
			}
		})
	}
}

func TestEditRefusesAChangeItCannotMakeSafely(t *testing.T) {
	cases := map[string]struct {
		text    string
		changes Changes
		reason  string
	}{
		"a plugins list with a comment": {"plugins = [\n  \"pull_requests\", # keep\n]\n", Changes{Plugins: []string{"events"}}, "comment"},
		"an mcp table written inline":   {"mcp = {}\n", Changes{MCPAddress: "127.0.0.1:7341"}, "not be valid"},
		"a result that does not load":   {"", Changes{Repositories: []string{"not a repository"}}, "owner/name"},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			edited, err := Edit(test.text, test.changes)

			if err == nil || !strings.Contains(err.Error(), test.reason) || edited != "" {
				t.Fatalf("error = %v, edited = %q, expected a refusal about %q", err, edited, test.reason)
			}
		})
	}
}

func TestEditOfTheStarterGivesAFileWithTheChoices(t *testing.T) {
	everything := []string{"pull_requests", "requests", "agent_plans", "agent_sessions", "workflows", "events", "operator"}
	cases := map[string]Changes{
		"the default":           {Plugins: []string{"pull_requests"}, Repositories: []string{"acme/reports"}},
		"everything":            {Plugins: everything, Repositories: []string{"~/git/storefront", "acme/reports"}, MCPAddress: "127.0.0.1:7341"},
		"without pull_requests": {Plugins: everything[1:], MCPAddress: "127.0.0.1:7341"},
		"nothing":               {Plugins: []string{}},
	}

	for name, changes := range cases {
		t.Run(name, func(t *testing.T) {
			edited, err := Edit(Starter(), changes)
			if err != nil {
				t.Fatal(err)
			}

			file, err := Parse("config.toml", edited)

			if err != nil {
				t.Fatal(err)
			}
			var repositories []string
			for _, entry := range file.Repositories {
				repositories = append(repositories, entry.Written())
			}
			if !slices.Equal(file.Plugins, changes.Plugins) || !slices.Equal(repositories, changes.Repositories) || file.MCP.Address != changes.MCPAddress {
				t.Fatalf("plugins = %v, repositories = %v, address = %q, expected %+v", file.Plugins, repositories, file.MCP.Address, changes)
			}
		})
	}
}

func TestTheLinesOfChangesAreTOMLThatSaysThem(t *testing.T) {
	changes := Changes{Plugins: []string{"events"}, Repositories: []string{"acme/reports"}, MCPAddress: "127.0.0.1:7341"}

	file, err := Parse("config.toml", changes.Lines())

	if err != nil || !slices.Equal(file.Plugins, changes.Plugins) || file.Repositories[0].Name != changes.Repositories[0] || file.MCP.Address != changes.MCPAddress {
		t.Fatalf("error = %v, lines:\n%s", err, changes.Lines())
	}
}
