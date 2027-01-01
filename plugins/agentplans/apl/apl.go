package apl

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentplans"
)

const commandSetting = "[agent_plans] command"

func init() {
	agentplans.RegisterDocuments("apl", newApl)
	agentplans.RegisterDocuments("external", newExternal)
}

var setupProgram = plugin.SetupProgram{
	Name:           "apl",
	Purpose:        "keeps the plans, research, and handoffs that the board lists",
	Install:        "brew install --cask ghmeier/tap/apl, or download it from https://github.com/ghmeier/agent-plan/releases",
	InstallCommand: []string{"brew", "install", "--cask", "ghmeier/tap/apl"},
	Update:         "brew upgrade --cask ghmeier/tap/apl, or the way you installed it",
	CheckCommand:   []string{"apl", "setup", "--check"},
	SetupCommand:   []string{"apl", "setup"},
	UnknownCommand: "unknown command 'setup'",
	NeedsOneOf:     []string{"claude", "codex", "pi", "agy"},
}

type commandDocuments struct {
	command              []string
	directory            string
	firstDocumentCommand string
	statusRefusal        string
	checks               []plugin.Check
	setupPrograms        []plugin.SetupProgram
}

func newApl(settings agentplans.DocumentsSettings) (agentplans.Documents, error) {
	if settings.Command != nil {
		return nil, fmt.Errorf(`%s is only read with documents = "external"`, commandSetting)
	}
	return commandDocuments{
		command:              []string{"apl"},
		directory:            ".apl",
		firstDocumentCommand: "apl new plan <name>",
		statusRefusal:        "changing a status needs apl " + minimumStatusVersion.String() + " or later",
		checks:               aplChecks(),
		setupPrograms:        []plugin.SetupProgram{setupProgram},
	}, nil
}

func newExternal(settings agentplans.DocumentsSettings) (agentplans.Documents, error) {
	switch {
	case settings.Command == nil:
		return nil, fmt.Errorf(`%s is required with documents = "external"`, commandSetting)
	case len(settings.Command) == 0 || settings.Command[0] == "":
		return nil, fmt.Errorf("%s must start with a program", commandSetting)
	}
	program := settings.Command[0]
	return commandDocuments{
		command:       settings.Command,
		statusRefusal: commandSetting + " cannot change a status",
		checks: []plugin.Check{{Title: commandSetting, Run: func() []plugin.Finding {
			return []plugin.Finding{plugin.ExecutableFinding(commandSetting, program)}
		}}},
	}, nil
}

type notInstalled struct{ program string }

func (missing notInstalled) Error() string {
	return missing.program + " is not installed, so there are no plans to list"
}

func (notInstalled) Is(target error) bool { return target == exec.ErrNotFound }

func (documents commandDocuments) run(checkout string, arguments ...string) ([]byte, error) {
	return shell.RunIn(checkout, append(slices.Clone(documents.command), arguments...)...)
}

type listing struct {
	Files []struct {
		File string `json:"file"`
		Path string `json:"path"`
		Type string `json:"type"`
		Meta struct {
			Title   string   `json:"title"`
			Status  string   `json:"status"`
			Tags    []string `json:"tags"`
			Author  string   `json:"author"`
			Created string   `json:"created"`
			Updated string   `json:"updated"`
			Pinned  bool     `json:"pinned"`
		} `json:"meta"`
		Links []struct {
			Branch string `json:"branch"`
			Commit string `json:"commit"`
		} `json:"links"`
	} `json:"files"`
}

func (documents commandDocuments) List(checkout string) ([]agentplans.Doc, error) {
	output, err := documents.run(checkout, "ls", "--json")
	if errors.Is(err, exec.ErrNotFound) {
		return nil, notInstalled{program: documents.command[0]}
	}
	if err != nil {
		return nil, err
	}
	var parsed listing
	if err := json.Unmarshal(output, &parsed); err != nil {
		return nil, fmt.Errorf("cannot read the output of %s ls: %w", documents.command[0], err)
	}
	docs := make([]agentplans.Doc, len(parsed.Files))
	for index, file := range parsed.Files {
		docs[index] = agentplans.Doc{
			File: file.File, Type: file.Type, Title: file.Meta.Title, Status: file.Meta.Status,
			Tags: file.Meta.Tags, Created: file.Meta.Created, Updated: file.Meta.Updated,
			Pinned: file.Meta.Pinned, Author: file.Meta.Author, Path: file.Path,
		}
		for _, link := range file.Links {
			docs[index].Links = append(docs[index].Links, agentplans.Link{Branch: link.Branch, Commit: link.Commit})
		}
	}
	return docs, nil
}

type typeListing struct {
	Types []struct {
		Name     string   `json:"name"`
		Statuses []string `json:"statuses"`
	} `json:"types"`
}

func (documents commandDocuments) Types(checkout string) (map[string][]string, error) {
	output, err := documents.run(checkout, "types", "--json")
	if err != nil {
		return nil, err
	}
	var parsed typeListing
	if err := json.Unmarshal(output, &parsed); err != nil {
		return nil, fmt.Errorf("cannot read the output of %s types: %w", documents.command[0], err)
	}
	statuses := make(map[string][]string, len(parsed.Types))
	for _, listed := range parsed.Types {
		statuses[listed.Name] = listed.Statuses
	}
	return statuses, nil
}

type noteListing struct {
	Entries []struct {
		Hash   string    `json:"hash"`
		Date   time.Time `json:"date"`
		Author string    `json:"author"`
		Doc    string    `json:"doc"`
		Text   string    `json:"text"`
	} `json:"entries"`
}

func (documents commandDocuments) Notes(checkout, file string, limit int) ([]agentplans.Note, error) {
	arguments := []string{"log"}
	if file != "" {
		arguments = append(arguments, file)
	}
	arguments = append(arguments, "--json", "-n", strconv.Itoa(limit))
	output, err := documents.run(checkout, arguments...)
	if err != nil {
		return nil, err
	}
	var parsed noteListing
	if err := json.Unmarshal(output, &parsed); err != nil {
		return nil, fmt.Errorf("cannot read the output of %s log: %w", documents.command[0], err)
	}
	notes := make([]agentplans.Note, len(parsed.Entries))
	for index, entry := range parsed.Entries {
		notes[index] = agentplans.Note{Hash: entry.Hash, Doc: entry.Doc, Author: entry.Author, Written: entry.Date, Text: entry.Text}
	}
	return notes, nil
}

func (documents commandDocuments) SetStatus(checkout, file, status string) error {
	_, err := documents.run(checkout, "set", file, "--status", status)
	if err != nil && strings.Contains(err.Error(), "unknown command") {
		return errors.New(documents.statusRefusal)
	}
	return err
}

func (documents commandDocuments) Path(checkout string, doc agentplans.Doc) string {
	if filepath.IsAbs(doc.Path) {
		return doc.Path
	}
	return filepath.Join(checkout, documents.directory, doc.File)
}

func (documents commandDocuments) Directory() string { return documents.directory }
func (documents commandDocuments) FirstDocumentCommand() string {
	return documents.firstDocumentCommand
}

func (documents commandDocuments) Checks() []plugin.Check { return documents.checks }

func (documents commandDocuments) SetupPrograms() []plugin.SetupProgram {
	return documents.setupPrograms
}
