package requests

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/config/configtest"
)

func TestSettingsReadProvidersAndCloneRootAndRejectWhatCannotBeUsed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cases := []struct {
		name      string
		top       string
		text      string
		providers []string
		cloneRoot string
		failure   string
	}{
		{name: "defaults", providers: []string{"github_issues"}, cloneRoot: filepath.Join(home, "git")},
		{name: "both keys", text: "providers = [\"shortcut\", \"github_issues\"]\nclone_root = \"/clones\"", providers: []string{"shortcut", "github_issues"}, cloneRoot: "/clones"},
		{name: "a shared clone root", top: `clone_root = "/shared"`, providers: []string{"github_issues"}, cloneRoot: "/shared"},
		{name: "its own clone root over the shared one", top: `clone_root = "/shared"`, text: `clone_root = "/own"`, providers: []string{"github_issues"}, cloneRoot: "/own"},
		{name: "no providers", text: "providers = []", failure: "[requests] providers must name at least one"},
		{name: "a blank name", text: `providers = [" "]`, failure: "[requests] providers must not contain an empty name"},
		{name: "a repeat", text: `providers = ["shortcut", "shortcut"]`, failure: `[requests] providers names "shortcut" more than once`},
		{name: "an unknown key", text: `provider = "shortcut"`, failure: `unknown key "provider"`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			file := configtest.Load(t, test.top+"\n[requests]\n"+test.text+"\n")

			loaded, err := loadSettings(file.Section, configtest.ResolveIn(t.TempDir()), file.CloneRoot)

			if test.failure != "" {
				if err == nil || !strings.Contains(err.Error(), test.failure) {
					t.Fatalf("error = %v, expected one containing %q", err, test.failure)
				}
				return
			}
			if err != nil || !slices.Equal(loaded.providerNames, test.providers) || loaded.cloneRoot != test.cloneRoot {
				t.Fatalf("settings = %+v, error = %v", loaded, err)
			}
		})
	}
}
