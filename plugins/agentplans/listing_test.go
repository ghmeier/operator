package agentplans

import (
	"strings"
	"testing"
)

func TestPinnedDocumentsAreListedFirstAndMarkedWithAPin(t *testing.T) {
	apl := installFakeApl(t, false)
	pinned := doc{file: "plan/pinned.md", kind: "plan", title: "Pinned plan", updated: "2026-12-01", pinned: true}
	newer := doc{file: "plan/newer.md", kind: "plan", title: "Newer plan", updated: "2026-12-13"}

	model := startedModel(t, apl.newCheckout(t, "storefront", newer, pinned))

	pinnedLine, newerLine := lineIndex(model, "Pinned plan"), lineIndex(model, "Newer plan")
	if pinnedLine < 0 || newerLine < pinnedLine {
		t.Fatalf("pinned line %d, newer line %d:\n%s", pinnedLine, newerLine, strings.Join(screenLines(model), "\n"))
	}
	if line := lineWith(model, pinned.title); !strings.Contains(line, "📌 "+pinned.title) {
		t.Fatalf("line = %q", line)
	}
	if line := lineWith(model, newer.title); strings.Contains(line, "📌") {
		t.Fatalf("line = %q", line)
	}
}

func TestAnAuthorTheProviderListsWinsOverTheAuthorOfTheGitCommit(t *testing.T) {
	apl := installFakeApl(t, false)
	listed := doc{file: "plan/listed.md", kind: "plan", title: "Listed author", updated: "2026-12-02", author: "Sign-in agent"}
	committed := doc{file: "plan/committed.md", kind: "plan", title: "Committed author", updated: "2026-12-01"}
	apl.gitLog = gitEntry("Ada Lovelace", "ada@example.test", "aaa", listed.file, committed.file)
	path := apl.newCheckout(t, "storefront", listed, committed)

	rows, err := apl.checkoutAt(path).rows(nil)

	if err != nil || len(rows) != 2 {
		t.Fatalf("rows = %+v, err = %v", rows, err)
	}
	if rows[0].Doc.Author != listed.author || rows[1].Doc.Author != "Ada Lovelace" {
		t.Fatalf("authors = %q and %q", rows[0].Doc.Author, rows[1].Doc.Author)
	}
}

func TestARowLocationIsTheDocumentsFileWithinTheProvidersDirectory(t *testing.T) {
	apl := installFakeApl(t, false)
	example := activePlan()
	path := apl.newCheckout(t, "storefront", example)
	withoutDirectory := checkout{name: "storefront", path: path, documents: documentsWithoutDirectory{apl}}

	inDirectory, err := apl.checkoutAt(path).rows(nil)
	without, withoutError := withoutDirectory.rows(nil)

	if err != nil || withoutError != nil {
		t.Fatalf("errors = %v and %v", err, withoutError)
	}
	if !strings.Contains(inDirectory[0].MessagePrefill(), "File: .apl/"+example.file+"\n") {
		t.Fatalf("prefill = %q", inDirectory[0].MessagePrefill())
	}
	if !strings.Contains(without[0].MessagePrefill(), "File: "+example.file+"\n") {
		t.Fatalf("prefill = %q", without[0].MessagePrefill())
	}
}
