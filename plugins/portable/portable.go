// Package portable connects command-line harnesses to the session board and operator agent.
package portable

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentsessions"
	"github.com/ghmeier/operator/plugins/agentsessions/agentsession"
	"github.com/ghmeier/operator/plugins/operator"
)

type harness struct {
	name        string
	interactive []string
	print       []string
}

var harnesses = []harness{
	{"pi", []string{"pi"}, []string{"pi", "--no-session", "--no-extensions", "-e", "builtin:mcp", "--no-skills", "--no-context-files", "--tools", "mcp__opr__*", "--exclude-tools", "mcp__opr__reply", "-p"}},
	{"antigravity", []string{"agy", "-i"}, []string{"agy", "-p"}},
}

func init() {
	for _, h := range harnesses {
		agentsessions.RegisterProvider(h.name, func(settings agentsessions.ProviderSettings) (agentsessions.Provider, error) {
			return session{Agent: agentsession.Agent(h.name), command: h.interactive, url: settings.ToolServerURL}, nil
		})
		operator.RegisterProvider(h.name, func(settings operator.ProviderSettings) (operator.Provider, error) {
			return newWorker(h.name, h.print, settings)
		})
	}
	operator.RegisterProvider("external", func(settings operator.ProviderSettings) (operator.Provider, error) {
		return newWorker("external", settings.Command, settings)
	})
}

type session struct {
	agentsession.Agent
	command []string
	url     string
}

func (session) DefaultOrder() int      { return 1 }
func (s session) Available() bool      { _, err := shell.LookPath(s.command[0]); return err == nil }
func (s session) QueuesMessages() bool { return true }

func (s session) StartCommand(_, prompt string) []string {
	if s.Agent == "pi" && (strings.HasPrefix(prompt, "-") || strings.HasPrefix(prompt, "@")) {
		prompt = " " + prompt
	}
	return append(slices.Clone(s.command), prompt)
}

func (s session) Checks() []plugin.Check { return checks(s.command[0], s.url) }

func checks(program, url string) []plugin.Check {
	checks := []plugin.Check{{Title: program, Run: func() []plugin.Finding {
		return []plugin.Finding{plugin.ProgramFinding(program, plugin.Finding{
			Severity: plugin.Problem, Text: program + " is not on the PATH.", Fix: "Install the configured coding harness or change providers.",
		})}
	}}}
	if url != "" {
		checks = append(checks, serverCheck(program, url))
	}
	return checks
}

type worker struct {
	name     string
	command  []string
	settings operator.ProviderSettings
}

func newWorker(name string, command []string, settings operator.ProviderSettings) (worker, error) {
	if len(command) == 0 || command[0] == "" {
		return worker{}, errors.New("[operator] external needs command, the program to run for each turn")
	}
	if settings.Effort != "" && name != "pi" {
		return worker{}, fmt.Errorf("[operator] %s does not support effort %q", name, settings.Effort)
	}
	args := slices.Clone(command)
	if name != "external" {
		options := []string{}
		if settings.Model != "" {
			options = append(options, "--model", settings.Model)
		}
		if settings.Effort != "" {
			options = append(options, "--thinking", settings.Effort)
		}
		args = slices.Insert(args, 1, options...)
	} else if settings.Model != "" {
		return worker{}, errors.New("[operator] specify the external model in command")
	}
	return worker{name, args, settings}, nil
}

func (w worker) Checks() []plugin.Check {
	if w.name == "external" {
		return checks(w.command[0], "")
	}
	return checks(w.command[0], w.settings.ToolServerURL)
}

func (w worker) Wake(ctx context.Context, prompt string) (operator.Reply, error) {
	instructions, err := w.settings.Instructions()
	if err != nil {
		return operator.Reply{}, err
	}
	directory, err := os.MkdirTemp("", "opr-turn-*")
	if err != nil {
		return operator.Reply{}, err
	}
	defer os.RemoveAll(directory)
	input := instructions + "\n\nUse the configured opr MCP server at " + w.settings.ToolServerURL + ".\n\n" + prompt
	args := slices.Clone(w.command)
	if w.name != "external" {
		args = append(args, input)
		input = ""
	}
	output, err := shell.RunInWithInputContext(ctx, directory, input, args...)
	reply := operator.Reply{Provider: w.name, Model: w.settings.Model}
	if err != nil {
		return reply, err
	}
	reply.Text = strings.TrimSpace(string(output))
	if reply.Text == "" {
		return reply, fmt.Errorf("%s printed no reply", w.name)
	}
	return reply, nil
}
