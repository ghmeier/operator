package requests

import (
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
	"github.com/ghmeier/operator/internal/shell"
)

func TestBoardShowsEveryProvidersRequestsNewestFirst(t *testing.T) {
	model := startedModel(t, map[string]*fakeProvider{
		"first":  listing(darkMode, exportBug),
		"second": listing(retries),
	})

	shown := screen(model)

	newest, middle, oldest := strings.Index(shown, retries.Title), strings.Index(shown, exportBug.Title), strings.Index(shown, darkMode.Title)
	if newest < 0 || middle < newest || oldest < middle {
		t.Fatalf("screen:\n%s", shown)
	}
	for _, expected := range []string{exportBug.ID, strings.Join(exportBug.Owners, ", "), strings.Join(exportBug.Labels, ", "), retries.Status, retries.Type} {
		if !strings.Contains(shown, expected) {
			t.Errorf("expected %q on the screen:\n%s", expected, shown)
		}
	}
}

func TestControlSequencesAndLineBreaksInWhatATrackerSaysDoNotReachTheTerminal(t *testing.T) {
	const sequence = "\x1b]0;x\a"
	hostile := exportBug
	hostile.Title, hostile.Type, hostile.Status, hostile.Labels = sequence+"two\n\nwords", sequence+"a\nbug", sequence+"still\nopen", []string{sequence + "top\nlabel"}
	hostile.Owners = []string{sequence + "some\none"}
	model := startedModel(t, map[string]*fakeProvider{"first": listing(hostile)})

	board := model.View()
	plugintest.Press(t, model, "f")
	menu := model.View()

	for _, shown := range []string{board, menu} {
		if strings.Contains(shown, "\x1b]") || strings.Contains(shown, "\a") {
			t.Errorf("screen: %q", shown)
		}
	}
	for _, expected := range []string{"two words", "a bug", "still open", "some one", "top label"} {
		if !strings.Contains(ansi.Strip(board), expected) {
			t.Errorf("expected %q on one line:\n%s", expected, ansi.Strip(board))
		}
	}
}

func TestOwnerFilterKeepsRequestsNobodyOwnsWhenEveryOwnerIsTurnedOff(t *testing.T) {
	model := startedModel(t, map[string]*fakeProvider{"first": listing(exportBug, darkMode)})

	plugintest.Press(t, model, "f", "6", "7", "esc")

	shown := screen(model)
	if !strings.Contains(shown, darkMode.Title) || strings.Contains(shown, exportBug.Title) {
		t.Fatalf("screen:\n%s", shown)
	}
}

func TestEnterShowsTheTitleStatusAddressAndBodyOfARequest(t *testing.T) {
	model := startedModel(t, map[string]*fakeProvider{"first": listing(exportBug)})

	plugintest.Press(t, model, "enter")

	shown := screen(model)
	for _, expected := range []string{exportBug.Title, exportBug.ID + " · " + exportBug.Status, exportBug.URL, exportBug.Body} {
		if !strings.Contains(shown, expected) {
			t.Errorf("expected %q on the screen:\n%s", expected, shown)
		}
	}
}

func TestOpenKeyOpensTheRequestInTheBrowser(t *testing.T) {
	var ran []string
	originalRun := shell.Run
	shell.Run = func(arguments ...string) ([]byte, error) {
		ran = arguments
		return nil, nil
	}
	t.Cleanup(func() { shell.Run = originalRun })
	model := startedModel(t, map[string]*fakeProvider{"first": listing(exportBug)})

	plugintest.Press(t, model, "o")

	if len(ran) != 2 || ran[1] != exportBug.URL {
		t.Fatalf("ran = %q", ran)
	}
}

func TestRefreshReportsRequestsThatOpenedClosedOrChangedStatus(t *testing.T) {
	provider := listing(exportBug, retries)
	recorder := &eventRecorder{}
	model := startedModel(t, map[string]*fakeProvider{"first": provider}, recorder)
	started := retries
	started.Status = "In progress"
	provider.answer(listed(started, darkMode))

	plugintest.Press(t, model, "r")

	expected := []string{
		EventStatusChanged + " sc-123: status changed from Ready to In progress",
		EventOpened + ` acme/billing#3: opened "Add a dark mode"`,
		EventClosed + " acme/storefront#12: closed or no longer listed",
	}
	if reported := recorder.take(); !slices.Equal(reported, expected) {
		t.Fatalf("reported = %q", reported)
	}
}

func TestASourceThatFailsKeepsItsRequestsAndReportsNoneOfThemClosed(t *testing.T) {
	provider := &fakeProvider{listings: []Listing{listed(exportBug), listed(darkMode)}}
	recorder := &eventRecorder{}
	model := startedModel(t, map[string]*fakeProvider{"first": provider}, recorder)
	provider.answer(listed(), failed("no access"))

	plugintest.Press(t, model, "r")

	expected := []string{EventClosed + " acme/storefront#12: closed or no longer listed"}
	if reported := recorder.take(); !slices.Equal(reported, expected) {
		t.Fatalf("reported = %q", reported)
	}
	shown := screen(model)
	if !strings.Contains(shown, darkMode.Title) || strings.Contains(shown, exportBug.Title) || !strings.Contains(shown, "first: no access") {
		t.Fatalf("screen:\n%s", shown)
	}
}

func TestRequestsOfASourceReadForTheFirstTimeAfterFailingAreNotReportedAsOpened(t *testing.T) {
	recovering := &fakeProvider{listings: []Listing{failed("no access")}}
	recorder := &eventRecorder{}
	model := startedModel(t, map[string]*fakeProvider{"first": recovering, "second": listing(retries)}, recorder)
	recovering.answer(listed(exportBug))

	plugintest.Press(t, model, "r")

	if reported := recorder.take(); len(reported) != 0 {
		t.Fatalf("reported = %q", reported)
	}
}

func TestALoadThatNothingAnsweredReturnsNilRows(t *testing.T) {
	board := &requestsBoard{providers: []*configuredProvider{{name: "first", provider: &fakeProvider{listings: []Listing{failed("no access")}}, lastListed: map[int][]Request{}}}}

	rows, err := board.load()

	if rows != nil || err == nil {
		t.Fatalf("rows = %#v, error = %v", rows, err)
	}
}

func TestARequestFoundByTwoSourcesIsListedOnceFromTheFirstEvenWhileItFails(t *testing.T) {
	elsewhere := retries
	elsewhere.Repository = "acme/billing"
	provider := &fakeProvider{listings: []Listing{listed(retries), listed(elsewhere)}}
	model := startedModel(t, map[string]*fakeProvider{"first": provider})
	provider.answer(failed("no access"), listed(elsewhere))

	plugintest.Press(t, model, "r")

	shown := screen(model)
	if strings.Count(shown, retries.Title) != 1 || !strings.Contains(shown, "storefront") || strings.Contains(shown, "billing") {
		t.Fatalf("screen:\n%s", shown)
	}
}

func TestRowsTakeTheListedDirectoryAsTheirCheckoutAndOtherwiseTheCloneRoot(t *testing.T) {
	cloneRoot := t.TempDir()
	unlisted := exportBug
	unlisted.Repository, unlisted.URL = "acme/unlisted", exportBug.URL+"-unlisted"
	directory := plugintest.Clone(t, filepath.Join(t.TempDir(), "elsewhere"))
	plugintest.ReplaceRemotes(t, map[string]map[string]string{directory: {"origin": "https://example.test/" + strings.ToUpper(exportBug.Repository)}})
	RegisterProvider("listed-directory", func(SectionDecoder, []string) (Provider, error) { return listing(exportBug, unlisted), nil })
	t.Cleanup(func() { providers.Unregister("listed-directory") })
	text := fmt.Sprintf("plugins = [%q]\nrepositories = [%q]\n[requests]\nproviders = [\"listed-directory\"]\nclone_root = %q\n", pluginName, directory, cloneRoot)
	host, err := plugin.NewHost("config.toml", configtest.Load(t, text), []plugin.Plugin{&requestsPlugin{}})
	if err != nil {
		t.Fatal(err)
	}

	plugintest.Start(t, host.Model())

	checkouts := map[string]string{}
	for _, row := range host.Rows(BoardName) {
		checkouts[row.(Row).Request.Repository] = row.(Row).Checkout
	}
	expected := map[string]string{exportBug.Repository: directory, unlisted.Repository: filepath.Join(cloneRoot, path.Base(unlisted.Repository))}
	if !maps.Equal(checkouts, expected) {
		t.Fatalf("checkouts = %v, expected %v", checkouts, expected)
	}
}

func TestRestoredRowsTakeTheCheckoutFromTheCurrentCloneRoot(t *testing.T) {
	saved, err := json.Marshal([]Row{{Request: exportBug, Checkout: "/old/storefront"}})
	if err != nil {
		t.Fatal(err)
	}
	board := &requestsBoard{cloneRoot: "/clones"}

	rows, err := board.restoreRows(saved)

	if err != nil || len(rows) != 1 || rows[0].(Row).Checkout != "/clones/storefront" || rows[0].Key() != exportBug.URL {
		t.Fatalf("rows = %+v, error = %v", rows, err)
	}
}
