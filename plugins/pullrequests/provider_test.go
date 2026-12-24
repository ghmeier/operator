package pullrequests

import (
	"slices"
	"testing"
)

func registerTestProvider(t *testing.T, name string, factory ProviderFactory) {
	t.Helper()
	RegisterProvider(name, factory)
	t.Cleanup(func() { providers.Unregister(name) })
}

func TestNewProviderBuildsTheRegisteredProviderWithTheSectionDecoderAndTheSharedRepositories(t *testing.T) {
	expected := newFakeProvider()
	var decoderGiven SectionDecoder
	var repositoriesGiven []string
	registerTestProvider(t, "fake", func(decodeSection SectionDecoder, repositories []string) (Provider, error) {
		decoderGiven, repositoriesGiven = decodeSection, repositories
		return expected, nil
	})
	decode := func(string, any) error { return nil }

	shared := []string{"acme/storefront"}

	provider, err := NewProvider("fake", decode, shared)

	if err != nil || provider != Provider(expected) || decoderGiven == nil {
		t.Fatalf("provider = %v, err = %v, decoder given = %v", provider, err, decoderGiven != nil)
	}
	if !slices.Equal(repositoriesGiven, shared) {
		t.Fatalf("repositories = %v, expected %v", repositoriesGiven, shared)
	}
}
