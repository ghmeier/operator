package plugin

import "github.com/ghmeier/operator/internal/ui"

const (
	nestingIndent       = "  "
	nestingPassingLine  = "│ "
	nestingSibling      = "├ "
	nestingFinalSibling = "└ "
)

type nestedRow struct {
	parent   int
	children []int
}

func nestUnderListedParents(rows []Row, parentKeys map[string]string) []nestedRow {
	nested := make([]nestedRow, len(rows))
	var ancestors []int
	for index, row := range rows {
		parentKey, hasParent := parentKeys[row.Key()]
		for len(ancestors) > 0 && (!hasParent || rows[ancestors[len(ancestors)-1]].Key() != parentKey) {
			ancestors = ancestors[:len(ancestors)-1]
		}
		nested[index].parent = -1
		if len(ancestors) > 0 {
			parent := ancestors[len(ancestors)-1]
			nested[index].parent = parent
			nested[parent].children = append(nested[parent].children, index)
		}
		ancestors = append(ancestors, index)
	}
	return nested
}

func connectsItsChildren(nested []nestedRow, parent int) bool {
	children := nested[parent].children
	if len(children) < 2 {
		return false
	}
	for _, child := range children {
		if len(nested[child].children) > 0 {
			return true
		}
	}
	return false
}

func nestingPrefixes(rows []Row, parentKeys map[string]string) []string {
	nested := nestUnderListedParents(rows, parentKeys)
	prefixes := make([]string, len(rows))
	prefixesBelow := make([]string, len(rows))
	for index, row := range nested {
		if row.parent < 0 {
			continue
		}
		own, below := nestingIndent, nestingIndent
		if connectsItsChildren(nested, row.parent) {
			siblings := nested[row.parent].children
			if index == siblings[len(siblings)-1] {
				own = nestingFinalSibling
			} else {
				own, below = nestingSibling, nestingPassingLine
			}
		}
		prefixes[index] = prefixesBelow[row.parent] + own
		prefixesBelow[index] = prefixesBelow[row.parent] + below
	}
	return prefixes
}

func prefixedCell(prefix string, cell []ui.Segment) []ui.Segment {
	if prefix == "" {
		return cell
	}
	return append([]ui.Segment{{Text: prefix, Style: ui.DimStyle}}, cell...)
}
