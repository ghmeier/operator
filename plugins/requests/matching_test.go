package requests

import (
	"slices"
	"testing"
)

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

func TestTextMentionsARequestByEveryFormPeopleWrite(t *testing.T) {
	tests := []struct {
		name       string
		repository string
		text       string
		mentioned  []string
	}{
		{"key", "billing", "Follows " + retries.Key + ".", []string{retries.ID}},
		{"address with more after it", "billing", "See [the story](" + retries.URL + "/retry-failed-payments).", []string{retries.ID}},
		{"ID from another repository", "billing", "Needs " + exportBug.ID + " first", []string{exportBug.ID}},
		{"short ID in its own repository", "storefront", "Fixes " + exportBug.ShortID + ".", []string{exportBug.ID}},
		{"short ID in another repository", "billing", "Fixes " + exportBug.ShortID + ".", nil},
		{"short ID after another repository", "storefront", "Fixes acme/billing" + exportBug.ShortID, nil},
		{"longer number", "storefront", exportBug.ShortID + "4 and " + exportBug.URL + "4", nil},
		{"several", "storefront", retries.ID + " and " + exportBug.ID, []string{retries.ID, exportBug.ID}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var mentioned []string
			for _, request := range MentionedIn(test.repository, test.text, []Request{retries, exportBug}) {
				mentioned = append(mentioned, request.ID)
			}

			if !slices.Equal(mentioned, test.mentioned) {
				t.Fatalf("mentioned = %q, expected %q", mentioned, test.mentioned)
			}
		})
	}
}
