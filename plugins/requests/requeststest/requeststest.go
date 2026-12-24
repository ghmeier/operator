package requeststest

import (
	"fmt"
	"testing"

	"github.com/ghmeier/operator/plugins/requests"
)

type provider struct {
	listed []requests.Request
}

func (provider *provider) Listings() []requests.Listing {
	return []requests.Listing{{Requests: provider.listed}}
}

func Register(t testing.TB, cloneRoot string, listed ...requests.Request) (settings string) {
	t.Helper()
	fake := &provider{listed: listed}
	name := fmt.Sprintf("fake-%p", fake)
	requests.RegisterProvider(name, func(requests.SectionDecoder, []string) (requests.Provider, error) {
		return fake, nil
	})
	return fmt.Sprintf("[requests]\nclone_root = %q\nproviders = [%q]\n", cloneRoot, name)
}
