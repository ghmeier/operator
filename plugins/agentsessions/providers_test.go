package agentsessions

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

type unavailableProvider struct{ *fakeProvider }

func (unavailableProvider) Available() bool { return false }

func providerNames(members []namedProvider) []string {
	names := make([]string, len(members))
	for index, member := range members {
		names[index] = member.name
	}
	return names
}

func TestSessionsFromSeveralProvidersMarkTheirPullRequestsAndMessagesGoToTheirOwnProvider(t *testing.T) {
	fixture := newBoardFixture()
	first := &fakeProvider{sessions: []Session{fixture.mentioning("storefront-1", fixture.signIn)}}
	fixture.second = &fakeProvider{sessions: []Session{fixture.mentioning("storefront-2", fixture.tidy)}}
	model := fixture.start(t, first)
	editorWrites(t, prefillFor(fixture)+"\n\nPlease rename the helper.")

	for _, title := range []string{fixture.signIn.Title, fixture.tidy.Title} {
		if line := lineWith(model, title); !strings.Contains(line, defaultMark) {
			t.Fatalf("line = %q, expected the mark", line)
		}
	}
	plugintest.Press(t, model, "c")
	plugintest.Press(t, model, "down", "c")

	if len(first.sent) != 1 || first.sent[0].session.Name != "storefront-1" || first.sent[0].session.Provider != "fake" {
		t.Fatalf("first provider sent = %+v", first.sent)
	}
	if len(fixture.second.sent) != 1 || fixture.second.sent[0].session.Name != "storefront-2" || fixture.second.sent[0].session.Provider != "second" {
		t.Fatalf("second provider sent = %+v", fixture.second.sent)
	}
}

func TestSessionsReportingARepositoryByOwnerAndByNameBothMarkTheirPullRequests(t *testing.T) {
	fixture := newBoardFixture()
	named := onBranch("claude-session", fixture.source.Name, fixture.signIn.HeadBranch)
	owned := onBranch("external-session", fixture.source.Owner+"/"+fixture.source.Name, fixture.tidy.HeadBranch)
	fixture.second = &fakeProvider{sessions: []Session{owned}}

	model := fixture.start(t, &fakeProvider{sessions: []Session{named}})

	for _, title := range []string{fixture.signIn.Title, fixture.tidy.Title} {
		if line := lineWith(model, title); !strings.Contains(line, defaultMark) {
			t.Fatalf("line = %q, expected the mark", line)
		}
	}
}

func TestSessionsOfTheWorkingProvidersStillShowWhenAnotherProviderFails(t *testing.T) {
	fixture := newBoardFixture()
	fixture.second = &fakeProvider{listErr: errors.New("the second tool is broken")}

	model := fixture.start(t, &fakeProvider{sessions: []Session{fixture.mentioning("storefront-1", fixture.signIn)}})

	if line := lineWith(model, fixture.signIn.Title); !strings.Contains(line, defaultMark) {
		t.Fatalf("line = %q, expected the mark", line)
	}
}

func TestTheSessionsBoardNamesEverySourceThatFails(t *testing.T) {
	exchange := &fakeExchange{listErr: errors.New("the exchange is broken")}
	useExchange(t, exchange)
	fixture := newBoardFixture()
	fixture.noPullRequests = true
	fixture.second = &fakeProvider{listErr: errors.New("the second tool is broken")}

	model := fixture.start(t, &fakeProvider{sessions: []Session{fixture.mentioning("storefront-1", fixture.signIn)}})

	if notice := statusLine(model); !strings.Contains(notice, fixture.second.listErr.Error()) || !strings.Contains(notice, exchange.listErr.Error()) {
		t.Fatalf("screen:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestSessionsFailWithEveryProvidersErrorWhenAllProvidersFail(t *testing.T) {
	combined := combinedProvider{members: []namedProvider{
		{name: "fake", provider: &fakeProvider{listErr: errors.New("first failure")}},
		{name: "second", provider: &fakeProvider{listErr: errors.New("second failure")}},
	}}

	_, err := combined.Sessions()

	if err == nil || !strings.Contains(err.Error(), "first failure") || !strings.Contains(err.Error(), "second failure") {
		t.Fatalf("error = %v", err)
	}
}

func TestDefaultProvidersAreTheRegisteredOnesThatReportAvailable(t *testing.T) {
	registerTestProvider(t, "alpha", func(ProviderSettings) (Provider, error) { return &fakeProvider{}, nil })
	registerTestProvider(t, "missing", func(ProviderSettings) (Provider, error) { return unavailableProvider{&fakeProvider{}}, nil })
	registerTestProvider(t, "omega", func(ProviderSettings) (Provider, error) { return &fakeProvider{}, nil })

	members, err := newNamedProviders(configuredProviders{}, ProviderSettings{})

	if names := providerNames(members); err != nil || !slices.Equal(names, []string{"alpha", "omega"}) {
		t.Fatalf("names = %v, error = %v", names, err)
	}
}

func TestNamingAnUnavailableProviderStillUsesIt(t *testing.T) {
	registerTestProvider(t, "missing", func(ProviderSettings) (Provider, error) { return unavailableProvider{&fakeProvider{}}, nil })

	members, err := newNamedProviders(configuredProviders{key: "providers", names: []string{"missing"}}, ProviderSettings{})

	if names := providerNames(members); err != nil || !slices.Equal(names, []string{"missing"}) {
		t.Fatalf("names = %v, error = %v", names, err)
	}
}

func TestNamingAnUnknownProviderListsTheRegisteredOnes(t *testing.T) {
	registerTestProvider(t, "alpha", func(ProviderSettings) (Provider, error) { return &fakeProvider{}, nil })

	_, err := newNamedProviders(configuredProviders{key: "providers", names: []string{"alpha", "nope"}}, ProviderSettings{})

	if err == nil || !strings.Contains(err.Error(), `[agent_sessions] providers names "nope"`) || !strings.Contains(err.Error(), "supported providers: alpha") {
		t.Fatalf("error = %v", err)
	}
}
