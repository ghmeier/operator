package plugin

import (
	"slices"
	"testing"
)

func TestNestedRowsConnectSiblingsOnlyWhenOneOfThemHasChildren(t *testing.T) {
	cases := []struct {
		name     string
		keys     []string
		parents  map[string]string
		expected []string
	}{
		{
			"only children are indented",
			[]string{"root", "child", "grandchild", "unrelated"},
			map[string]string{"child": "root", "grandchild": "child"},
			[]string{"", "  ", "    ", ""},
		},
		{
			"siblings without children are indented",
			[]string{"root", "first", "second"},
			map[string]string{"first": "root", "second": "root"},
			[]string{"", "  ", "  "},
		},
		{
			"a line passes the rows below an earlier sibling",
			[]string{"root", "middle", "first", "first-child", "first-grandchild", "second", "second-child"},
			map[string]string{
				"middle": "root", "first": "middle", "first-child": "first", "first-grandchild": "first-child",
				"second": "middle", "second-child": "second",
			},
			[]string{"", "  ", "  ├ ", "  │   ", "  │     ", "  └ ", "      "},
		},
		{
			"a row whose parent is not listed is not nested",
			[]string{"orphan", "orphan-child"},
			map[string]string{"orphan": "missing", "orphan-child": "orphan"},
			[]string{"", "  "},
		},
		{
			"a row separated from its parent by an unrelated row is not nested",
			[]string{"root", "unrelated", "child"},
			map[string]string{"child": "root"},
			[]string{"", "", ""},
		},
	}

	for _, example := range cases {
		rows := make([]Row, len(example.keys))
		for index, key := range example.keys {
			rows[index] = fakeRow{key: key}
		}

		if prefixes := nestingPrefixes(rows, example.parents); !slices.Equal(prefixes, example.expected) {
			t.Errorf("%s: prefixes = %q, expected %q", example.name, prefixes, example.expected)
		}
	}
}
