package requests

import (
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

var lastWeek = time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)

var exportBug = Request{
	ID: "acme/storefront#12", URL: "https://example.test/storefront/issues/12", Key: "issue-12", KeyRepository: "acme/storefront", ShortID: "#12",
	Repository: "acme/storefront", Title: "Export drops rows", Body: "The last page of the export is missing.",
	Status: "open", Owners: []string{"pat", "sam-example"}, Labels: []string{"billing", "urgent"}, Updated: lastWeek,
}

var darkMode = Request{
	ID: "acme/billing#3", URL: "https://example.test/billing/issues/3", Key: "issue-3", KeyRepository: "acme/billing",
	Repository: "acme/billing", Title: "Add a dark mode", Status: "open", Updated: lastWeek.Add(-time.Hour),
}

var retries = Request{
	ID: "sc-123", URL: "https://example.test/story/123", Key: "sc-123", Repository: "acme/storefront",
	Title: "Retry failed payments", Type: "feature", Status: "Ready", Updated: lastWeek.Add(time.Hour),
}

type fakeProvider struct {
	mutex    sync.Mutex
	listings []Listing
}

func (provider *fakeProvider) Listings() []Listing {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	return slices.Clone(provider.listings)
}

func (provider *fakeProvider) answer(listings ...Listing) {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	provider.listings = listings
}

func listed(requests ...Request) Listing { return Listing{Requests: requests} }

func failed(message string) Listing { return Listing{Err: errors.New(message)} }

func listing(requests ...Request) *fakeProvider {
	return &fakeProvider{listings: []Listing{listed(requests...)}}
}

type eventRecorder struct {
	mutex  sync.Mutex
	events []plugin.Event
}

func (*eventRecorder) Name() string { return "recorder" }

func (*eventRecorder) Flags(*flag.FlagSet) {}

func (recorder *eventRecorder) Setup(host *plugin.Host) error {
	host.Subscribe(func(events []plugin.Event) tea.Cmd {
		recorder.mutex.Lock()
		defer recorder.mutex.Unlock()
		recorder.events = append(recorder.events, events...)
		return nil
	})
	return nil
}

func (recorder *eventRecorder) take() []string {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	var reported []string
	for _, event := range recorder.events {
		reported = append(reported, event.Kind+" "+event.Summary)
	}
	recorder.events = nil
	return reported
}

func hostFor(t *testing.T, text string, fakes map[string]*fakeProvider, others ...plugin.Plugin) *plugin.Host {
	t.Helper()
	var names []string
	for _, name := range []string{"first", "second"} {
		if fake, given := fakes[name]; given {
			RegisterProvider(name, func(SectionDecoder, []string) (Provider, error) { return fake, nil })
			t.Cleanup(func() { providers.Unregister(name) })
			names = append(names, fmt.Sprintf("%q", name))
		}
	}
	enabled := []string{fmt.Sprintf("%q", pluginName)}
	for _, other := range others {
		enabled = append(enabled, fmt.Sprintf("%q", other.Name()))
	}
	configuration := fmt.Sprintf("plugins = [%s]\n%s[requests]\nclone_root = \"/clones\"\nproviders = [%s]\n",
		strings.Join(enabled, ", "), text, strings.Join(names, ", "))
	host, err := plugin.NewHost("config.toml", configtest.Load(t, configuration), append([]plugin.Plugin{&requestsPlugin{}}, others...))
	if err != nil {
		t.Fatal(err)
	}
	return host
}

func startedModel(t *testing.T, fakes map[string]*fakeProvider, others ...plugin.Plugin) *plugin.Model {
	t.Helper()
	model := hostFor(t, "", fakes, others...).Model()
	plugintest.Resize(t, model, 200, 30)
	plugintest.Start(t, model)
	return model
}

func screen(model *plugin.Model) string { return ansi.Strip(model.View()) }
