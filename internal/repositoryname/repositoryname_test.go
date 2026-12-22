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
