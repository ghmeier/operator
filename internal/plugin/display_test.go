package plugin

import (
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

func headerLine(model *Model) string { return tableLines(model)[0] }

func TestBoardDrawsOnlyTheListedColumnsInTheListedOrderIncludingOnesAnotherPluginAdds(t *testing.T) {
	rows := groceries()
	stock := stockColumn(func([]Row) []Fetch { return []Fetch{stockFor(map[string]any{rows[0].Key(): "12 left"})} })
	board := groceryBoard(newRowSource(rows...))
	board.Display.Columns = []string{stock.Header, nameColumn().Header}
	adder := fakePlugin{name: "adder", setup: func(host *Host) error {
		host.AddColumn(board.Name, stock)
		return nil
	}}

	model := modelFor(t, adder, boardPlugin("owner", board))

	header := headerLine(model)
	if strings.Contains(header, groupColumn().Header) {
		t.Fatalf("header = %q, expected no unlisted column", header)
	}
	if strings.Index(header, stock.Header) > strings.Index(header, nameColumn().Header) || !strings.Contains(header, stock.Header) {
		t.Fatalf("header = %q, expected %q before %q", header, stock.Header, nameColumn().Header)
	}
	if line := lineWith(model, rows[0].(fakeRow).name); !strings.Contains(line, "12 left") {
		t.Fatalf("line = %q, expected the stock", line)
	}
}

func TestListedColumnStillDrawsItsWithinColumnInsideIt(t *testing.T) {
	rows := groceries()
	board := boardWithMarks(rows, markColumn("Group", "*", rows[0].Key()))
	board.Display.Columns = []string{nameColumn().Header, groupColumn().Header}

	model := modelForBoard(t, board)

	if line := lineWith(model, rows[0].(fakeRow).name); !strings.Contains(line, rows[0].(fakeRow).group+" *") {
		t.Fatalf("line = %q, expected the group followed by the mark", line)
	}
}

func TestClickingAColumnOfAReorderedBoardCopiesTheCellDrawnThere(t *testing.T) {
	rows := groceries()
	board := groceryBoard(newRowSource(rows...))
	board.Display.Columns = []string{groupColumn().Header, nameColumn().Header}
	model := modelForBoard(t, board)
	copied := plugintest.ReplaceClipboard(t, nil)

	plugintest.Click(t, model, 1, 2)
	plugintest.Click(t, model, 1, 2)

	if !slices.Equal(*copied, []string{rows[0].(fakeRow).group}) {
		t.Fatalf("copied = %v, expected the group of the first row", *copied)
	}
}

func TestUnlistedColumnStillReportsItsChanges(t *testing.T) {
	rows := groceries()
	levels := map[string]any{rows[0].Key(): "12 left"}
	stock := stockColumn(func([]Row) []Fetch { return []Fetch{stockFor(levels)} })
	stock.Changes = func(row Row, previous, current any) []Event {
		if previous == current {
			return nil
		}
		return []Event{{RowKey: row.Key(), Kind: "restocked"}}
	}
	board := boardWithStock(rows, nil)
	board.Columns[len(board.Columns)-1] = stock
	board.Display.Columns = []string{nameColumn().Header}
	model, _, recorders := watchedModel(t, board, 1)
	levels[rows[0].Key()] = "3 left"

	plugintest.Press(t, model, "r")

	if kinds := recorders[0].kinds(); !slices.Equal(kinds, []string{"restocked"}) {
		t.Fatalf("kinds = %v", kinds)
	}
}

func TestSummaryLineShowsOnlyTheListedFiltersWhileTheFilterMenuListsAll(t *testing.T) {
	board := boardWithFacets(groceries(), groupFacet(), sizeFacet("s"))
	board.Display.Filters = []string{sizeFacet("s").Title}
	model := modelForBoard(t, board)

	if line := lines(model)[0]; strings.Contains(line, groupFacet().Title) || !strings.HasPrefix(line, sizeFacet("s").Title) {
		t.Fatalf("summary line = %q, expected only %q", line, sizeFacet("s").Title)
	}
	plugintest.Press(t, model, "f")
	if menu := screenText(model); !strings.Contains(menu, groupFacet().Title) || !strings.Contains(menu, sizeFacet("s").Title) {
		t.Fatalf("menu:\n%s", menu)
	}
}

func TestDisplayOfABoardThatNamesSomethingItDoesNotHaveIsRejectedWithTheKeyAndTheBoard(t *testing.T) {
	rows := groceries()
	cases := []struct {
		name    string
		display Display
		want    []string
	}{
		{"unknown column", Display{Columns: []string{"Nmae"}}, []string{"[owner] columns", `"Nmae"`, "groceries board", "Name, Group"}},
		{"column whose plugin is switched off", Display{Columns: []string{stockColumn(nil).Header}}, []string{"[owner] columns", `"Stock"`, "groceries board"}},
		{"column drawn within another", Display{Columns: []string{"Mark *"}}, []string{"[owner] columns", `"Mark *"`, `"Group"`, "groceries board"}},
		{"repeated column", Display{Columns: []string{"Name", "Name"}}, []string{"[owner] columns", `"Name"`, "more than once"}},
		{"empty column list", Display{Columns: []string{}}, []string{"[owner] columns", "at least one column"}},
		{"unknown filter", Display{Filters: []string{"Sizes"}}, []string{"[owner] filters", `"Sizes"`, "groceries board", "Groups"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			board := boardWithMarks(rows, markColumn("Group", "*", rows[0].Key()))
			board.Display = testCase.display

			_, err := buildHost(t, `plugins = ["owner"]`, boardPlugin("owner", board))

			if err == nil {
				t.Fatal("expected an error")
			}
			for _, fragment := range testCase.want {
				if !strings.Contains(err.Error(), fragment) {
					t.Fatalf("error = %q, expected it to contain %q", err, fragment)
				}
			}
		})
	}
}

func TestSectionFillsAnEmbeddedDisplayAndAcceptsItsKeysUnderStrictDecoding(t *testing.T) {
	var section struct {
		Display
		Fruit string `toml:"fruit"`
	}
	reader := fakePlugin{name: "fake", setup: func(host *Host) error { return host.Section("fake", &section) }}

	_, err := buildHost(t, "plugins = [\"fake\"]\n[fake]\nfruit = \"apple\"\ncolumns = [\"Name\", \"Group\"]\nfilters = [\"Groups\"]\n", reader)

	if err != nil || !slices.Equal(section.Columns, []string{"Name", "Group"}) || !slices.Equal(section.Filters, []string{"Groups"}) {
		t.Fatalf("section = %+v, err = %v", section, err)
	}
}

func TestEmptyColumnListInTheFileDecodesAsListedSoItIsRejected(t *testing.T) {
	var section struct{ Display }
	reader := fakePlugin{name: "owner", setup: func(host *Host) error {
		if err := host.Section("owner", &section); err != nil {
			return err
		}
		board := groceryBoard(newRowSource(groceries()...))
		board.Display = section.Display
		host.AddBoard(board)
		return nil
	}}

	_, err := buildHost(t, "plugins = [\"owner\"]\n[owner]\ncolumns = []\n", reader)

	if err == nil || !strings.Contains(err.Error(), "at least one column") {
		t.Fatalf("err = %v", err)
	}
}
