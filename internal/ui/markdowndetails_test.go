package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func plainLines(lines []string) []string {
	var plain []string
	for _, line := range lines {
		plain = append(plain, strings.TrimRight(ansi.Strip(line), " "))
	}
	return plain
}

func TestRenderMarkdownShowsADetailsBlockAsATitledIndentedSection(t *testing.T) {
	for name, example := range map[string]struct {
		body  string
		lines []string
	}{
		"between paragraphs": {
			"Before\n\n<details>\n<summary>Claude Notes</summary>\n\n- verify: passed\n\n</details>\n\nAfter",
			[]string{"  Before", "", "  ▾ Claude Notes", "    • verify: passed", "", "  After"},
		},
		"without blank lines": {
			"Before\n<DETAILS open>\n<summary>Notes</summary>\nplain body\n</details> After",
			[]string{"  Before", "", "  ▾ Notes", "    plain body", "", "  After"},
		},
		"nested": {
			"<details>\n<summary>Outer</summary>\n\ntext\n\n<details>\n<summary>Inner</summary>\n\nmore\n\n</details>\n\n</details>",
			[]string{"  ▾ Outer", "    text", "", "    ▾ Inner", "      more"},
		},
		"no content": {
			"<details><summary>Empty</summary></details>\n\nAfter",
			[]string{"  ▾ Empty", "", "  After"},
		},
		"a long summary": {
			"<details><summary>one two three four five six seven</summary></details>",
			[]string{"  ▾ one two three four five six", "    seven"},
		},
		"inline tags in the summary": {
			"<details><summary><b>Two</b>\n  <code>files</code></summary></details>",
			[]string{"  ▾ Two files"},
		},
		"character references in the summary": {
			"<details><summary>Ready &amp; &lt;done&gt;</summary></details>",
			[]string{"  ▾ Ready & <done>"},
		},
		"no summary": {
			"<details>\n\nhidden\n\n</details>",
			[]string{"  ▾ Details", "    hidden"},
		},
		"an empty summary": {
			"<details><summary> </summary></details>",
			[]string{"  ▾ Details"},
		},
		"a closing tag in fenced code right after the summary": {
			"<details>\n<summary>Code</summary>\n```\n</details>\n```\n</details>",
			[]string{"  ▾ Code", "      </details>"},
		},
		"a closing tag in a code span": {
			"<details>\n<summary>Code</summary>\nwrite `</details>` last\n</details>",
			[]string{"  ▾ Code", "    write  </details>  last"},
		},
	} {
		lines := plainLines(RenderMarkdown(example.body, 36))

		if !slices.Equal(lines, example.lines) {
			t.Errorf("%s: lines = %q, expected %q", name, lines, example.lines)
		}
	}
}

func TestRenderMarkdownLeavesDetailsTagsThatAreNotABlockAsText(t *testing.T) {
	const block = "<details><summary>Title</summary>\nbody\n</details>"
	for name, body := range map[string]string{
		"fenced code":   "```\n" + block + "\n```\n",
		"indented code": "Text\n\n    <details>\n    </details>\n",
		"a code span":   "Write `<details>` and\n`</details>` around it.",
		"a comment":     "<!--\n" + block + "\n-->\n\nAfter",
		"a list item":   "- item\n\n  <details>\n  <summary>Title</summary>\n\n  body\n\n  </details>\n",
		"a quote":       "> <details>\n> <summary>Title</summary>\n>\n> body\n>\n> </details>\n",
		"never closed":  "<details>\n<summary>Title</summary>\n\nbody\n",
	} {
		lines := RenderMarkdown(body, 80)

		if expected := renderMarkdownText(body, 80); !slices.Equal(lines, expected) {
			t.Errorf("%s: lines = %q, expected %q", name, plainLines(lines), plainLines(expected))
		}
	}
}

func TestRenderMarkdownStopsIndentingDetailsBlocksBeforeLinesOutgrowTheWidth(t *testing.T) {
	const width, depth, innermost = 40, 100, "innermost"
	body := strings.Repeat("<details>\n\n", depth) + innermost + "\n\n" + strings.Repeat("</details>\n\n", depth)

	lines := plainLines(RenderMarkdown(body, width))

	for _, line := range lines {
		if ansi.StringWidth(line) > width {
			t.Fatalf("a line is %d wide: %q", ansi.StringWidth(line), line)
		}
	}
	if !strings.Contains(strings.Join(lines, "\n"), innermost) {
		t.Fatalf("lines = %q", lines)
	}
}
