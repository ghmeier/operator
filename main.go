package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/images"
	"github.com/ghmeier/operator/internal/migration"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/setupform"
	"github.com/ghmeier/operator/internal/terminalinput"
	_ "github.com/ghmeier/operator/plugins/agentplans"
	_ "github.com/ghmeier/operator/plugins/agentplans/apl"
	_ "github.com/ghmeier/operator/plugins/agentplans/github"
	_ "github.com/ghmeier/operator/plugins/agentsessions"
	_ "github.com/ghmeier/operator/plugins/agentsessions/agentsession"
	_ "github.com/ghmeier/operator/plugins/agentsessions/claude"
	_ "github.com/ghmeier/operator/plugins/agentsessions/codex"
	_ "github.com/ghmeier/operator/plugins/agentsessions/external"
	_ "github.com/ghmeier/operator/plugins/events"
	_ "github.com/ghmeier/operator/plugins/operator"
	_ "github.com/ghmeier/operator/plugins/operator/claude"
	_ "github.com/ghmeier/operator/plugins/operator/codex"
	_ "github.com/ghmeier/operator/plugins/portable"
	_ "github.com/ghmeier/operator/plugins/pullrequests"
	_ "github.com/ghmeier/operator/plugins/pullrequests/github"
	_ "github.com/ghmeier/operator/plugins/requests"
	_ "github.com/ghmeier/operator/plugins/requests/githubissues"
	_ "github.com/ghmeier/operator/plugins/requests/shortcut"
	_ "github.com/ghmeier/operator/plugins/tickets"
	_ "github.com/ghmeier/operator/plugins/workflows"
	_ "github.com/ghmeier/operator/plugins/workflows/github"
)

var version = "dev"

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func buildHost(path string) (*plugin.Host, error) {
	file, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	return plugin.NewHost(path, file, plugin.Registered())
}

func moveFromPrsUnlessReadOnly(path string, once bool, out io.Writer) error {
	if once {
		return nil
	}
	return migration.MoveFromPrs(path, out)
}

func terminalWidth() int {
	if columns, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && columns > 0 {
		return columns
	}
	if width, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
		return width
	}
	return 120
}

func main() {
	plugin.RegisterFlags(plugin.Registered(), flag.CommandLine)
	once := flag.Bool("once", false, "print the tables and exit")
	configurationFlag := flag.String("config", "", "path to the configuration file")
	initialize := flag.Bool("init", false, "write a starter configuration file and exit")
	setup := flag.Bool("setup", false, "set up the configuration file, asking what to show in a terminal, check the machine, and exit")
	reference := flag.Bool("reference", false, "print the commented starter configuration, which shows every setting, and exit")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("opr", version)
		return
	}

	if *reference {
		fmt.Print(config.Starter())
		return
	}

	path, err := config.ResolvePath(*configurationFlag)
	if err != nil {
		fail(err)
	}
	if err := moveFromPrsUnlessReadOnly(path, *once, os.Stderr); err != nil {
		fail(err)
	}
	if *initialize {
		if err := config.WriteStarter(path); err != nil {
			fail(err)
		}
		fmt.Println("Wrote", path)
		return
	}
	if *setup {
		fmt.Println("opr", version)
		streams := plugin.SetupStreams{Input: os.Stdin, Output: os.Stdout, ErrorOutput: os.Stderr}
		// Bubble Tea moves the cursor whatever TERM says, and a dumb terminal shows those sequences as text.
		if os.Getenv("TERM") != "dumb" && term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) {
			streams.Questions = setupform.New(os.Stdin, os.Stdout)
		}
		problems, interrupted := plugin.WriteSetup(streams, path, plugin.Registered())
		if interrupted {
			os.Exit(130)
		}
		if problems {
			os.Exit(1)
		}
		return
	}
	host, err := buildHost(path)
	if err != nil {
		fail(err)
	}

	if *once {
		err = host.PrintOnce(os.Stdout, terminalWidth())
	} else {
		model, modelErr := host.InteractiveModel()
		if modelErr != nil {
			fail(modelErr)
		}
		output := images.NewLockedOutput(os.Stdout)
		host.EnableImages(output)
		stopServingTools := model.ServeTools()
		options := []tea.ProgramOption{tea.WithOutput(output), tea.WithAltScreen(), tea.WithMouseCellMotion()}
		// kitty keeps the alternate screen's images apart, so they can only be deleted before Bubble Tea leaves it.
		options = append(options, tea.WithFilter(func(_ tea.Model, message tea.Msg) tea.Msg {
			switch message.(type) {
			case tea.QuitMsg, tea.InterruptMsg:
				host.Images().Release()
			}
			return message
		}))
		if term.IsTerminal(int(os.Stdin.Fd())) {
			options = append(options, tea.WithInput(terminalinput.NewReader(os.Stdin)))
		}
		_, err = tea.NewProgram(model, options...).Run()
		stopServingTools()
		model.Shutdown()
	}
	if err != nil {
		fail(err)
	}
}
