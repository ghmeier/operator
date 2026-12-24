package repositoryname

import "testing"

func TestSameComparesFullNamesOnlyWhenBothHaveAnOwnerAndIgnoresCase(t *testing.T) {
	tests := []struct {
		name   string
		first  string
		second string
		same   bool
	}{
		{"a full name and a bare one", "acme/storefront", "storefront", true},
		{"different owners", "acme/storefront", "other/storefront", false},
		{"different names", "storefront", "billing", false},
		{"full names in another case", "Acme/Storefront", "acme/storefront", true},
		{"a bare name in another case", "acme/storefront", "StoreFront", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			same := Same(test.first, test.second)

			if same != test.same {
				t.Fatalf("Same(%q, %q) = %t", test.first, test.second, same)
			}
		})
	}
}

func TestFromRemoteAddressTakesTheLastTwoPartsOfAnAddressWithAHost(t *testing.T) {
	const repository = "acme/storefront"
	cases := map[string]struct {
		address  string
		readable bool
	}{
		"scp-like":                 {"git@github.com:acme/storefront.git", true},
		"an ssh alias":             {"work:acme/storefront", true},
		"ssh":                      {"ssh://git@example.test:22/acme/storefront.git", true},
		"https":                    {"https://example.test/acme/storefront", true},
		"a trailing slash":         {"https://example.test/acme/storefront.git/", true},
		"more than two parts":      {"https://example.test/group/acme/storefront.git", true},
		"one part":                 {"git@example.test:storefront.git", false},
		"a path on this machine":   {"/srv/git/acme/storefront.git", false},
		"a file address":           {"file:///srv/git/acme/storefront.git", false},
		"parts that are not names": {"https://example.test/acme/store%20front", false},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			found, readable := FromRemoteAddress(test.address)

			if readable != test.readable || readable && found != repository {
				t.Fatalf("FromRemoteAddress(%q) = %q, %v", test.address, found, readable)
			}
		})
	}
}
