package events

import (
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
)

func TestStoreLoadsEventsRecordedByAnotherStoreOnTheSameFile(t *testing.T) {
	path := databasePathIn(t)
	recorded := plugin.Event{Board: "pull_requests", RowKey: "storefront#12", Kind: "ci_failed", Summary: "CI failed", Detail: "lint step", Actor: "reviewer", Time: time.Now()}
	if err := openedStore(t, path).record([]plugin.Event{recorded}); err != nil {
		t.Fatal(err)
	}

	loaded, err := openedStore(t, path).latest(10)

	if err != nil || len(loaded) != 1 {
		t.Fatalf("loaded = %+v, error = %v", loaded, err)
	}
	if got := loaded[0]; got.Board != recorded.Board || got.RowKey != recorded.RowKey || got.Kind != recorded.Kind ||
		got.Summary != recorded.Summary || got.Detail != recorded.Detail || got.Actor != recorded.Actor || !got.Time.Equal(recorded.Time) {
		t.Fatalf("loaded %+v, expected %+v", got.Event, recorded)
	}
}

func TestStoreSharesNewEventsBetweenStoresOpenAtTheSameTime(t *testing.T) {
	path := databasePathIn(t)
	first, second := openedStore(t, path), openedStore(t, path)

	if err := first.record([]plugin.Event{{Summary: "from the first", Time: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	if err := second.record([]plugin.Event{{Summary: "from the second", Time: time.Now()}}); err != nil {
		t.Fatal(err)
	}

	loaded, err := first.latest(10)
	if err != nil || len(loaded) != 2 || loaded[0].Summary != "from the second" {
		t.Fatalf("loaded = %+v, error = %v", loaded, err)
	}
}

func TestStoreKeepsAnEventWithTheSameIDOnlyOnceEvenFromAnotherStore(t *testing.T) {
	path := databasePathIn(t)
	repeated := plugin.Event{ID: "comment-1", Summary: "reviewer commented", Time: time.Now()}
	if err := openedStore(t, path).record([]plugin.Event{repeated}); err != nil {
		t.Fatal(err)
	}
	other := openedStore(t, path)

	if err := other.record([]plugin.Event{repeated, {ID: "comment-2", Summary: "second", Time: time.Now()}}); err != nil {
		t.Fatal(err)
	}

	loaded, err := other.latest(10)
	if err != nil || len(loaded) != 2 {
		t.Fatalf("loaded = %+v, error = %v", loaded, err)
	}
}

func TestStoreKeepsEveryEventThatHasNoID(t *testing.T) {
	history := openedStore(t, databasePathIn(t))
	unnamed := plugin.Event{Summary: "CI failed", Time: time.Now()}

	if err := history.record([]plugin.Event{unnamed, unnamed}); err != nil {
		t.Fatal(err)
	}

	loaded, err := history.latest(10)
	if err != nil || len(loaded) != 2 {
		t.Fatalf("loaded = %+v, error = %v", loaded, err)
	}
}

func TestStoreOpensADatabaseMadeByAnEarlierVersionAndKeepsItsEvents(t *testing.T) {
	path := databasePathIn(t)
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	kept := plugin.Event{Kind: "ci_failed", Summary: "CI failed"}
	_, err = old.Exec(`CREATE TABLE events (id INTEGER PRIMARY KEY, time INTEGER NOT NULL, board TEXT NOT NULL, row_key TEXT NOT NULL, kind TEXT NOT NULL, summary TEXT NOT NULL, detail TEXT NOT NULL)`)
	if err == nil {
		_, err = old.Exec(`INSERT INTO events (time, board, row_key, kind, summary, detail) VALUES (1, '', '', ?, ?, '')`, kept.Kind, kept.Summary)
	}
	old.Close()
	if err != nil {
		t.Fatal(err)
	}

	history := openedStore(t, path)
	recorded := plugin.Event{ID: "comment-1", Actor: "reviewer", Summary: "reviewer commented", Data: json.RawMessage(`{"round":2}`), Time: time.Now()}
	if err := history.record([]plugin.Event{recorded}); err != nil {
		t.Fatal(err)
	}

	loaded, err := history.search(searchFilter{EventQuery: plugin.EventQuery{Limit: 10}, withData: true})
	if err != nil || len(loaded) != 2 || loaded[0].Actor != recorded.Actor || string(loaded[0].Data) != string(recorded.Data) || loaded[1].Summary != kept.Summary {
		t.Fatalf("loaded = %+v, error = %v", loaded, err)
	}
}

func TestStoreKeepsEventsWithTheSameIDOnDifferentBoards(t *testing.T) {
	history := openedStore(t, databasePathIn(t))
	first := plugin.Event{ID: "42", Board: "pull_requests", Summary: "first", Time: time.Now()}
	second := plugin.Event{ID: "42", Board: "workflows", Summary: "second", Time: time.Now()}

	if err := history.record([]plugin.Event{first, second}); err != nil {
		t.Fatal(err)
	}

	loaded, err := history.latest(10)
	if err != nil || len(loaded) != 2 {
		t.Fatalf("loaded = %+v, error = %v", loaded, err)
	}
}

func TestStoreSearchForAMentionCountsOnlyEventsThatNameItAsAWholeTowardsTheLimit(t *testing.T) {
	history := openedStore(t, databasePathIn(t))
	started := time.Now()
	named := plugin.Event{Summary: "look at #79.", Time: started}
	inDetail := plugin.Event{Summary: "replied", Detail: "Fixed (#79)", Time: started.Add(time.Second)}
	longer := []plugin.Event{{Summary: "look at #790", Time: started.Add(2 * time.Second)}, {Summary: "item#79x", Time: started.Add(3 * time.Second)}}
	if err := history.record(append([]plugin.Event{named, inDetail}, longer...)); err != nil {
		t.Fatal(err)
	}

	found, err := history.search(searchFilter{EventQuery: plugin.EventQuery{Mentions: []string{"#79"}, Limit: 2}})

	if err != nil || len(found) != 2 || found[0].Summary != inDetail.Summary || found[1].Summary != named.Summary {
		t.Fatalf("found = %+v, error = %v", found, err)
	}
}
