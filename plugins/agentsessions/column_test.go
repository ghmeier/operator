package agentsessions

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/ui"
)

func TestSessionColumnMarksThePullRequestThatASessionWorksOn(t *testing.T) {
	fixture := newBoardFixture()
	session := fixture.workingOn("storefront-1", fixture.signIn)

	model := fixture.start(t, &fakeProvider{sessions: []Session{session}})

	if header := lineWith(model, "Review requested"); strings.Contains(header, columnHeader) {
		t.Fatalf("header = %q, expected no column of its own", header)
	}
	if line := lineWith(model, fixture.signIn.Title); !strings.Contains(line, defaultMark) {
		t.Fatalf("line = %q, expected the mark", line)
	}
	if line := lineWith(model, fixture.tidy.Title); strings.Contains(line, defaultMark) {
		t.Fatalf("line = %q, expected no mark for the other pull request", line)
	}
}

func TestSessionColumnMarksThePullRequestOnWhoseBranchASessionWorksInTheSameRepository(t *testing.T) {
	fixture := newBoardFixture()
	session := onBranch("storefront-2", fixture.source.Name, fixture.signIn.HeadBranch)

	model := fixture.start(t, &fakeProvider{sessions: []Session{session}})

	if line := lineWith(model, fixture.signIn.Title); !strings.Contains(line, defaultMark) {
		t.Fatalf("line = %q, expected the mark", line)
	}
}

func TestSessionColumnIgnoresASessionOnTheSameBranchInAnotherRepositoryAndASessionWithoutABranch(t *testing.T) {
	fixture := newBoardFixture()
	session := onBranch("warehouse-1", "warehouse", fixture.signIn.HeadBranch)
	scratch := Session{ID: "id-scratch", Name: "scratch-1"}
	fixture.tidy.HeadBranch = ""

	model := fixture.start(t, &fakeProvider{sessions: []Session{session, scratch}})

	for _, pullRequest := range []string{fixture.signIn.Title, fixture.tidy.Title} {
		if line := lineWith(model, pullRequest); line == "" || strings.Contains(line, defaultMark) {
			t.Fatalf("line = %q, expected the pull request without a session", line)
		}
	}
}

func TestSessionColumnShowsTheMarkOnceHoweverManySessionsMatch(t *testing.T) {
	fixture := newBoardFixture()
	older := fixture.workingOn("storefront-1", fixture.signIn)
	newer := fixture.workingOn("storefront-2", fixture.signIn)
	newer.LastActive = older.LastActive.Add(time.Hour)

	model := fixture.start(t, &fakeProvider{sessions: []Session{older, newer}})

	line := lineWith(model, fixture.signIn.Title)
	if strings.Count(line, defaultMark) != 1 || strings.Contains(line, older.Name) || strings.Contains(line, newer.Name) {
		t.Fatalf("line = %q, expected one mark and no session names", line)
	}
}

func TestSavedSessionColumnValuesAreRestoredToTheTypeTheColumnDraws(t *testing.T) {
	fixture := newBoardFixture()
	matched := map[string]any{fixture.signIn.URL: matchedSessions{fixture.workingOn("storefront-1", fixture.signIn)}}
	saved, err := json.Marshal(matched)
	if err != nil {
		t.Fatal(err)
	}

	restored, err := sessionColumn(combinedProvider{}, "", "", nil).Restore(saved)

	if err != nil || !reflect.DeepEqual(restored, matched) {
		t.Fatalf("restored = %+v, err = %v, expected %+v", restored, err, matched)
	}
}

func TestSessionCellShowsTheMarkAndWhetherTheSessionIsWorkingOrWaitingForYou(t *testing.T) {
	for _, mark := range []string{defaultMark, ""} {
		for status, symbol := range map[Status]string{StatusIdle: "", StatusUnknown: "", StatusBusy: "⚡", StatusBlocked: "❗"} {
			cell := sessionColumn(combinedProvider{}, mark, "", nil).Cell(nil, matchedSessions{{Status: status}})

			if shown := ui.PlainText(cell); shown != mark+symbol {
				t.Errorf("%s with the mark %q shows %q, expected %q", status, mark, shown, mark+symbol)
			}
		}
	}
}

func TestWorksOnPullRequestCountsWhatASessionWorksOnAndNotWhatItMentions(t *testing.T) {
	fixture := newBoardFixture()
	pullRequest := fixture.signIn
	repository, otherOwner := pullRequest.Repository.Name, "someone/"+pullRequest.Repository.Name
	reference := PullRequestReference{Repository: pullRequest.Repository.FullName(), Number: pullRequest.Number}
	onHeadBranch := func(repository string) Session { return onBranch("session", repository, pullRequest.HeadBranch) }
	named := func(name, repository string) Session { return onBranch(name, repository, "main") }
	working := func(reference PullRequestReference) Session {
		session := named("session", repository)
		session.WorksOn = []PullRequestReference{reference}
		return session
	}
	mentioning := named("session", repository)
	mentioning.PullRequests = []PullRequestReference{reference}
	handedOff := named(handOffSessionName(pullRequestSessionName(pullRequest), "claude"), repository)
	handedOff.Provider = "claude"

	for name, tested := range map[string]struct {
		session  Session
		expected bool
	}{
		"works on it": {working(reference), true},
		"works on it, repository in another case":      {working(PullRequestReference{Repository: strings.ToUpper(reference.Repository), Number: reference.Number}), true},
		"works on that number in another repository":   {working(PullRequestReference{Repository: otherOwner, Number: reference.Number}), false},
		"only mentions it":                             {mentioning, false},
		"on its head branch":                           {onHeadBranch(repository), true},
		"on the main branch, editing its head branch":  {Session{Repository: repository, Branch: "main", ClaimedBranches: []BranchReference{{Repository: pullRequest.Repository.FullName(), Branch: pullRequest.HeadBranch}}}, true},
		"on its head branch, repository with an owner": {onHeadBranch(pullRequest.Repository.FullName()), true},
		"on its head branch in another owner's":        {onHeadBranch(otherOwner), false},
		"named for it":                                 {named(pullRequestSessionName(pullRequest), repository), true},
		"named for it by a hand off":                   {handedOff, true},
		"named for it in another owner's":              {named(pullRequestSessionName(pullRequest), otherOwner), false},
	} {
		if found := worksOnPullRequest(tested.session, pullRequest); found != tested.expected {
			t.Errorf("%s: worksOnPullRequest = %v, expected %v", name, found, tested.expected)
		}
	}
}
