package plugin

import (
	"errors"
	"flag"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

func assertRejectedNamingTheFileOnce(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error containing %q", parts)
	}
	if strings.Count(err.Error(), "config.toml") != 1 {
		t.Fatalf("error %q should name the file exactly once", err)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Fatalf("error %q should contain %q", err, part)
		}
	}
}

func recordingPlugin(name string, order *[]string) fakePlugin {
	return fakePlugin{name: name, setup: func(*Host) error {
		*order = append(*order, name)
		return nil
	}}
}

func TestNewHostSetsUpOnlyTheEnabledPluginsInTheOrderTheFileListsThem(t *testing.T) {
	var order []string
	first, second, unlisted := recordingPlugin("first", &order), recordingPlugin("second", &order), recordingPlugin("unlisted", &order)

	_, err := buildHost(t, `plugins = ["second", "first"]`, first, second, unlisted)

	if err != nil || !reflect.DeepEqual(order, []string{second.name, first.name}) {
		t.Fatalf("set up %v, err = %v", order, err)
	}
}

func TestNewHostRejectsAnUnknownPluginAndListsTheRegisteredOnes(t *testing.T) {
	var order []string
	first, second := recordingPlugin("first", &order), recordingPlugin("second", &order)

	_, err := buildHost(t, `plugins = ["missing"]`, first, second)

	assertRejectedNamingTheFileOnce(t, err, `"missing"`, first.name, second.name)
}

func TestNewHostRejectsAPluginListedTwice(t *testing.T) {
	var order []string
	only := recordingPlugin("only", &order)

	_, err := buildHost(t, `plugins = ["only", "only"]`, only)

	assertRejectedNamingTheFileOnce(t, err, `"only"`)
	if len(order) != 1 {
		t.Fatalf("the plugin was set up %d times", len(order))
	}
}

func TestRegisterFlagsAsksEveryPluginIncludingThoseThatAreNotEnabled(t *testing.T) {
	var registered []string
	flagPlugin := func(name string) fakePlugin {
		return fakePlugin{name: name, flags: func(flags *flag.FlagSet) {
			flags.Bool(name, false, "")
			registered = append(registered, name)
		}}
	}
	flags := flag.NewFlagSet("test", flag.ContinueOnError)

	RegisterFlags([]Plugin{flagPlugin("enabled"), flagPlugin("disabled")}, flags)

	if !reflect.DeepEqual(registered, []string{"enabled", "disabled"}) || flags.Lookup("disabled") == nil {
		t.Fatalf("flags registered by %v", registered)
	}
}

func TestRegisterRefusesAnotherPluginUnderTheSameName(t *testing.T) {
	original := registered
	t.Cleanup(func() { registered = original })
	registered = nil
	Register(fakePlugin{name: "twice"})

	defer func() {
		if recover() == nil {
			t.Fatal("registering a name twice should panic")
		}
	}()
	Register(fakePlugin{name: "twice"})
}

func TestRegisteredReturnsThePluginsInRegistrationOrder(t *testing.T) {
	original := registered
	t.Cleanup(func() { registered = original })
	registered = nil
	Register(fakePlugin{name: "first"})
	Register(fakePlugin{name: "second"})

	names := []string{}
	for _, plugin := range Registered() {
		names = append(names, plugin.Name())
	}

	if !reflect.DeepEqual(names, []string{"first", "second"}) {
		t.Fatalf("registered = %v", names)
	}
}

func TestSectionDecodesThePluginsTableAndRejectsAKeyItDoesNotDeclare(t *testing.T) {
	type settings struct {
		Fruit string `toml:"fruit"`
	}
	read := func(text string) (settings, error) {
		var result settings
		plugin := fakePlugin{name: "fake", setup: func(host *Host) error { return host.Section("fake", &result) }}
		_, err := buildHost(t, "plugins = [\"fake\"]\n"+text, plugin)
		return result, err
	}

	decoded, decodeErr := read("[fake]\nfruit = \"apple\"\n")
	_, misspelt := read("[fake]\nfruti = \"apple\"\n")

	if decodeErr != nil || decoded.Fruit != "apple" {
		t.Fatalf("decoded = %+v, err = %v", decoded, decodeErr)
	}
	assertRejectedNamingTheFileOnce(t, misspelt, "[fake]", "fruti")
}

func TestNewHostAcceptsTheEditorTableAndTheTablesOfRegisteredPlugins(t *testing.T) {
	enabled := fakePlugin{name: "enabled"}
	disabled := fakePlugin{name: "disabled"}

	_, err := buildHost(t, "plugins = [\"enabled\"]\n[editor]\nname = \"Zed\"\n[enabled]\n[disabled]\n", enabled, disabled)

	if err != nil {
		t.Fatal(err)
	}
}

func TestNewHostAcceptsATableThatSomePluginAskedForThroughSection(t *testing.T) {
	asking := fakePlugin{name: "asking", setup: func(host *Host) error {
		var ignored struct{}
		return host.Section("backend", &ignored)
	}}

	_, err := buildHost(t, "plugins = [\"asking\"]\n[backend]\n", asking)

	if err != nil {
		t.Fatal(err)
	}
}

func TestNewHostRejectsATableNoPluginReads(t *testing.T) {
	asking := fakePlugin{name: "asking"}

	_, err := buildHost(t, "plugins = [\"asking\"]\n[stranger]\n", asking)

	assertRejectedNamingTheFileOnce(t, err, "[stranger]", "editor", asking.name)
}

func TestNewHostNamesTheFileOnceForAFailureOfAPluginsSetup(t *testing.T) {
	failing := fakePlugin{name: "failing", setup: func(*Host) error { return errorForTests }}

	_, err := buildHost(t, `plugins = ["failing"]`, failing)

	assertRejectedNamingTheFileOnce(t, err, errorForTests.Error())
}

func TestNewHostDoesNotNameTheFileForAMistakeOnTheCommandLine(t *testing.T) {
	failing := fakePlugin{name: "failing", setup: func(*Host) error { return UsageError(errorForTests) }}

	_, err := buildHost(t, `plugins = ["failing"]`, failing)

	if err == nil || err.Error() != errorForTests.Error() {
		t.Fatalf("error = %v, expected the plugin's message alone", err)
	}
}

func failingPlugin(name string, failure error) fakePlugin {
	return fakePlugin{name: name, setup: func(*Host) error { return failure }}
}

func TestNewHostReportsTheFailureOfEveryPluginAndNamesTheFileOnce(t *testing.T) {
	first := failingPlugin("first", errors.New("[first] is wrong"))
	working := fakePlugin{name: "working"}
	second := failingPlugin("second", errors.New("[second] is wrong"))

	_, err := buildHost(t, `plugins = ["first", "missing", "working", "working", "second"]`, first, working, second)

	assertRejectedNamingTheFileOnce(t, err, "[first] is wrong", `unknown plugin "missing"`, `"working" more than once`, "[second] is wrong")
}

func TestNewHostReportsAnUnknownPluginListedTwiceAsUnknownOnce(t *testing.T) {
	_, err := buildHost(t, `plugins = ["missing", "missing"]`)

	if err == nil || strings.Count(err.Error(), "unknown plugin") != 1 || !strings.Contains(err.Error(), `"missing" more than once`) {
		t.Fatalf("error = %v, expected one unknown plugin and one repeated name", err)
	}
}

func TestNewHostListsSeveralFailuresUnderTheNameOfTheFile(t *testing.T) {
	first := failingPlugin("first", errors.New("[first] is wrong"))
	second := failingPlugin("second", errors.New("[second] is wrong"))

	_, err := buildHost(t, `plugins = ["first", "second"]`, first, second)

	expected := "config.toml:\n  [first] is wrong\n  [second] is wrong"
	if err == nil || err.Error() != expected {
		t.Fatalf("error = %v, expected %q", err, expected)
	}
}

func TestNewHostDoesNotReportAnUnknownTableWhenAPluginFailed(t *testing.T) {
	failing := failingPlugin("failing", errorForTests)

	_, err := buildHost(t, "plugins = [\"failing\"]\n[provider_of_failing]\n", failing)

	if err == nil || strings.Contains(err.Error(), "provider_of_failing") {
		t.Fatalf("error = %v, expected the plugin's failure alone", err)
	}
}

func TestNewHostKeepsAMistakeOnTheCommandLineApartFromTheFilesMistakes(t *testing.T) {
	configured := failingPlugin("configured", errors.New("[configured] is wrong"))
	flagged := failingPlugin("flagged", UsageError(errorForTests))

	_, err := buildHost(t, `plugins = ["configured", "flagged"]`, configured, flagged)

	expected := errorForTests.Error() + "\nconfig.toml: [configured] is wrong"
	if err == nil || err.Error() != expected {
		t.Fatalf("error = %v, expected %q", err, expected)
	}
}

func TestAddColumnReachesABoardOfAPluginSetUpLaterAndAppendsInPluginOrder(t *testing.T) {
	stock, later := stockColumn(nil), stockColumn(nil)
	later.Header = "Later"
	addColumn := func(name string, column Column) fakePlugin {
		return fakePlugin{name: name, setup: func(host *Host) error {
			host.AddColumn("groceries", column)
			return nil
		}}
	}
	owner := boardPlugin("owner", groceryBoard(newRowSource(groceries()...)))

	model := modelFor(t, addColumn("adder", stock), owner, addColumn("later", later))

	headers := []string{}
	for _, column := range model.current().spec.Columns {
		headers = append(headers, column.Header)
	}
	if expected := []string{"Name", "Group", stock.Header, later.Header}; !reflect.DeepEqual(headers, expected) {
		t.Fatalf("headers = %v, expected %v", headers, expected)
	}
}

func TestAddColumnToABoardThatDoesNotExistNamesThePluginAndTheBoard(t *testing.T) {
	adder := fakePlugin{name: "adder", setup: func(host *Host) error {
		host.AddColumn("missing-board", stockColumn(nil))
		return nil
	}}

	_, err := buildHost(t, `plugins = ["adder"]`, adder)

	assertRejectedNamingTheFileOnce(t, err, `"adder"`, `"missing-board"`)
}

func TestAddActionToABoardThatDoesNotExistNamesThePluginAndTheBoard(t *testing.T) {
	adder := fakePlugin{name: "adder", setup: func(host *Host) error {
		host.AddAction("missing-board", Action{Key: "x", Run: doNothing})
		return nil
	}}

	_, err := buildHost(t, `plugins = ["adder"]`, adder)

	assertRejectedNamingTheFileOnce(t, err, `"adder"`, `"missing-board"`)
}

func TestAddActionToABoardOfAPluginThatIsNotEnabledIsAnError(t *testing.T) {
	adder := fakePlugin{name: "adder", setup: func(host *Host) error {
		host.AddAction("groceries", Action{Key: "x", Run: doNothing})
		return nil
	}}
	owner := boardPlugin("owner", groceryBoard(newRowSource()))

	_, err := buildHost(t, `plugins = ["adder"]`, adder, owner)

	assertRejectedNamingTheFileOnce(t, err, `"adder"`, `"groceries"`)
}

func TestAnActionWithoutARunFunctionIsRejectedNamingTheBoardAndKey(t *testing.T) {
	board := groceryBoard(newRowSource())
	board.Actions = []Action{{Key: "x"}}

	_, err := buildHost(t, `plugins = ["owner"]`, boardPlugin("owner", board))

	assertRejectedNamingTheFileOnce(t, err, `"groceries"`, `"x"`, "Run")
}

func TestEnabledIsTrueOnlyForPluginsTheFileLists(t *testing.T) {
	var seen = map[string]bool{}
	probe := fakePlugin{name: "probe", setup: func(host *Host) error {
		for _, name := range []string{"probe", "listed", "unlisted"} {
			seen[name] = host.Enabled(name)
		}
		return nil
	}}

	_, err := buildHost(t, `plugins = ["probe", "listed"]`, probe, fakePlugin{name: "listed"}, fakePlugin{name: "unlisted"})

	if err != nil {
		t.Fatal(err)
	}
	if !seen["probe"] || !seen["listed"] || seen["unlisted"] {
		t.Fatalf("Enabled answered %v", seen)
	}
}

func TestEnabledAnswersTheSameWhateverTheSetupOrder(t *testing.T) {
	for _, plugins := range []string{`["probe", "listed"]`, `["listed", "probe"]`} {
		var listedWasEnabled bool
		probe := fakePlugin{name: "probe", setup: func(host *Host) error {
			listedWasEnabled = host.Enabled("listed")
			return nil
		}}

		_, err := buildHost(t, "plugins = "+plugins, probe, fakePlugin{name: "listed"})

		if err != nil || !listedWasEnabled {
			t.Fatalf("plugins = %s: error %v, listed enabled = %v", plugins, err, listedWasEnabled)
		}
	}
}

func columnForGroceriesIfEnabled() fakePlugin {
	return fakePlugin{name: "adder", setup: func(host *Host) error {
		if host.Enabled("owner") {
			host.AddColumn("groceries", stockColumn(nil))
		}
		return nil
	}}
}

func TestPluginGuardingItsColumnWithEnabledAddsItOnlyWhenTheBoardsPluginIsOn(t *testing.T) {
	owner := boardPlugin("owner", groceryBoard(newRowSource()))

	off, offErr := buildHost(t, `plugins = ["adder"]`, columnForGroceriesIfEnabled(), owner)
	on, onErr := buildHost(t, `plugins = ["adder", "owner"]`, columnForGroceriesIfEnabled(), owner)

	if offErr != nil || onErr != nil {
		t.Fatalf("errors = %v, %v", offErr, onErr)
	}
	if len(off.boards) != 0 {
		t.Fatalf("boards = %v", off.boards)
	}
	if columns := on.boards[0].Columns; columns[len(columns)-1].Header != stockColumn(nil).Header {
		t.Fatalf("columns = %v", columns)
	}
}

func TestTwoActionsCannotShareAKeyOnOneBoardButMayOnDifferentBoards(t *testing.T) {
	board := groceryBoard(newRowSource())
	board.Actions = []Action{{Key: "x", Run: doNothing}}
	adder := fakePlugin{name: "adder", setup: func(host *Host) error {
		host.AddAction("groceries", Action{Key: "x", Run: doNothing})
		return nil
	}}

	other := groceryBoard(newRowSource())
	other.Name = "other"
	other.Actions = []Action{{Key: "x", Run: doNothing}}

	_, err := buildHost(t, `plugins = ["owner", "adder"]`, boardPlugin("owner", board), adder)
	_, differentBoardsErr := buildHost(t, `plugins = ["owner", "other"]`, boardPlugin("owner", board), boardPlugin("other", other))

	assertRejectedNamingTheFileOnce(t, err, `"x"`)
	if differentBoardsErr != nil {
		t.Fatal(differentBoardsErr)
	}
}

func TestAnActionCannotClaimAKeyTheHostUses(t *testing.T) {
	for _, key := range reservedKeys {
		board := groceryBoard(newRowSource())
		board.Actions = []Action{{Key: key, Run: doNothing}}

		_, err := buildHost(t, `plugins = ["owner"]`, boardPlugin("owner", board))

		assertRejectedNamingTheFileOnce(t, err, `"`+key+`"`)
	}
}

func TestABoardMayHaveAtMostOneFlexibleColumn(t *testing.T) {
	board := groceryBoard(newRowSource())
	other := groupColumn()
	other.Flexible = true
	board.Columns = append(board.Columns, other)

	_, err := buildHost(t, `plugins = ["owner"]`, boardPlugin("owner", board))

	assertRejectedNamingTheFileOnce(t, err, "flexible")
}

func TestAFacetCannotCycleOnAKeyTheFilterMenuUses(t *testing.T) {
	for _, key := range []string{"f", "j", "1", " "} {
		board := groceryBoard(newRowSource())
		board.Facets = []Facet{sizeFacet(key)}

		_, err := buildHost(t, `plugins = ["owner"]`, boardPlugin("owner", board))

		assertRejectedNamingTheFileOnce(t, err, "filter menu")
	}
}

func TestTwoBoardsCannotShareAName(t *testing.T) {
	first, second := boardPlugin("one", groceryBoard(newRowSource())), boardPlugin("two", groceryBoard(newRowSource()))

	_, err := buildHost(t, `plugins = ["one", "two"]`, first, second)

	assertRejectedNamingTheFileOnce(t, err, `"groceries"`, first.name, second.name)
}

func TestHostRowFindsALoadedRowByKeyAndReportsAMissingKeyOrBoard(t *testing.T) {
	source := newRowSource(groceries()...)
	host, err := buildHost(t, "plugins = [\"fake\"]\n", boardPlugin("fake", groceryBoard(source)))
	if err != nil {
		t.Fatal(err)
	}
	plugintest.Start(t, host.Model())
	expected := groceries()[1]

	found, hasFound := host.Row("groceries", expected.Key())
	_, hasMissingKey := host.Row("groceries", "no-such-key")
	_, hasMissingBoard := host.Row("no-such-board", expected.Key())

	if !hasFound || found != expected {
		t.Fatalf("found = %v, %v, expected %v", found, hasFound, expected)
	}
	if hasMissingKey || hasMissingBoard {
		t.Fatalf("a missing key was found: %v, a missing board was found: %v", hasMissingKey, hasMissingBoard)
	}
}

func TestHostRowsAreEveryLoadedRowOfABoardIncludingFilteredOnes(t *testing.T) {
	board := groceryBoard(newRowSource(groceries()...))
	fruitOnly := groupFacet()
	fruitOnly.Selected = []string{"fruit"}
	board.Facets = []Facet{fruitOnly}
	host, err := buildHost(t, "plugins = [\"fake\"]\n", boardPlugin("fake", board))
	if err != nil {
		t.Fatal(err)
	}
	plugintest.Start(t, host.Model())

	rows := host.Rows("groceries")

	if !slices.Equal(rows, groceries()) || host.Rows("no-such-board") != nil {
		t.Fatalf("rows = %v, of a missing board = %v", rows, host.Rows("no-such-board"))
	}
}

func TestShutdownRunsTheFunctionsPluginsRegisteredInOrder(t *testing.T) {
	var order []string
	first := fakePlugin{name: "first", setup: func(host *Host) error {
		host.OnShutdown(func() { order = append(order, "first") })
		return nil
	}}
	second := fakePlugin{name: "second", setup: func(host *Host) error {
		host.OnShutdown(func() { order = append(order, "second") })
		return nil
	}}
	host, err := buildHost(t, "plugins = [\"first\", \"second\"]\n", first, second)
	if err != nil {
		t.Fatal(err)
	}

	host.Model().Shutdown()

	if !reflect.DeepEqual(order, []string{"first", "second"}) {
		t.Fatalf("order = %v", order)
	}
}

func TestInteractiveModelRejectsAConfigurationWithoutBoardsAndNamesTheFileOnce(t *testing.T) {
	host, err := buildHost(t, `plugins = []`)
	if err != nil {
		t.Fatal(err)
	}

	_, err = host.InteractiveModel()

	assertRejectedNamingTheFileOnce(t, err, "no enabled plugin adds a board")
}

type providingPlugin struct {
	fakePlugin
	tables []string
}

func (providing providingPlugin) ProviderTables() []string { return providing.tables }

func TestTheTablesOfTheProvidersOfAPluginThatIsOffAreAccepted(t *testing.T) {
	providing := providingPlugin{fakePlugin: fakePlugin{name: "off"}, tables: []string{"forge"}}
	cases := map[string]struct {
		table    string
		accepted bool
	}{
		"its provider's": {providing.tables[0], true},
		"a misspelling":  {"froge", false},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := buildHost(t, "plugins = []\n["+test.table+"]\nanything = 1\n", providing)

			if (err == nil) != test.accepted {
				t.Fatalf("[%s]: error = %v, expected accepted = %v", test.table, err, test.accepted)
			}
		})
	}
}
