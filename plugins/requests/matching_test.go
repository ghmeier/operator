package requests

import "testing"

func TestARequestIsNamedOnlyByItsKeyAsAWholeWordInItsOwnRepository(t *testing.T) {
	everywhere, oneRepository := retries, exportBug
	tests := []struct {
		name       string
		request    Request
		repository string
		text       string
		named      bool
	}{
		{"followed by a dash", everywhere, "storefront", everywhere.Key + "-retries", true},
		{"between slashes", everywhere, "storefront", "someone/" + everywhere.Key + "/x", true},
		{"in another case", everywhere, "storefront", "SC-123", true},
		{"followed by a digit", everywhere, "storefront", everywhere.Key + "4", false},
		{"after a letter", everywhere, "storefront", "mi" + everywhere.Key, false},
		{"again after a longer word", everywhere, "storefront", everywhere.Key + "4 " + everywhere.Key, true},
		{"its repository by name", oneRepository, "storefront", oneRepository.Key, true},
		{"its repository in full", oneRepository, oneRepository.KeyRepository, oneRepository.Key, true},
		{"the same name under another owner", oneRepository, "other/storefront", oneRepository.Key, false},
		{"another repository", oneRepository, "billing", oneRepository.Key, false},
		{"no repository", oneRepository, "", oneRepository.Key, false},
		{"a request without a key", Request{}, "storefront", "anything - at all", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			named := test.request.IsNamedIn(test.repository, test.text)

			if named != test.named {
				t.Fatalf("IsNamedIn(%q, %q) = %t", test.repository, test.text, named)
			}
		})
	}
}
