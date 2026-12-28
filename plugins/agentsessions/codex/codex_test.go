package codex

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/ghmeier/operator/plugins/agentsessions"
)

func TestSessionsDescribeACliSessionAndLeaveOutExecAndSubagentThreads(t *testing.T) {
	fake := installFakeCodex(t)
	started := now.Add(-2 * time.Hour)
	latest := now.Add(-time.Hour)
	subagent := map[string]any{"subagent": map[string]any{"thread_spawn": map[string]any{"parent_thread_id": "cli-1"}}}
	fake.writeIndex(t, indexLine("cli-1", "first name"), indexLine("cli-1", "Fix the sign-in form"))
	fake.writeRollout(t, "cli-1", latest,
		metaRecord("cli-1", "cli", "/work/operator", "feature/sign-in", "git@github.com:ghmeier/operator.git", started),
		messageRecord("user", "Look at https://github.com/ghmeier/operator/pull/12 and .apl/plan/2026-12-20-sign-in.md", started),
		messageRecord("assistant", "Also https://github.com/ghmeier/operator/pull/7", latest))
	fake.writeRollout(t, "exec-1", latest, metaRecord("exec-1", "exec", "/work/operator", "feature/sign-in", "git@github.com:ghmeier/operator.git", started))
	fake.writeRollout(t, "sub-1", latest, metaRecord("sub-1", subagent, "/work/operator", "feature/sign-in", "git@github.com:ghmeier/operator.git", started))

	found := listSessions(t)

	if len(found) != 1 {
		t.Fatalf("sessions = %+v", found)
	}
	session := found[0]
	expectedPullRequests := []agentsessions.PullRequestReference{{Repository: "ghmeier/operator", Number: 7}, {Repository: "ghmeier/operator", Number: 12}}
	if session.ID != "cli-1" || session.Name != "Fix the sign-in form" || session.Repository != "operator" || session.Branch != "feature/sign-in" {
		t.Fatalf("session = %+v", session)
	}
	if !slices.Equal(session.PullRequests, expectedPullRequests) || !slices.Equal(session.WorksOn, expectedPullRequests) || !slices.Equal(session.Documents, []agentsessions.DocumentReference{{File: "plan/2026-12-20-sign-in.md"}}) || !session.LastActive.Equal(latest) {
		t.Fatalf("session = %+v, expected pull requests %v", session, expectedPullRequests)
	}
}

func TestSessionsFallBackToTheIdAndTheDirectoryNameWhenThereIsNoIndexEntryOrRemote(t *testing.T) {
	fake := installFakeCodex(t)
	modified := now.Add(-time.Hour)
	fake.writeRollout(t, "cli-2", modified, metaRecord("cli-2", "vscode", "/work/storefront", "", "", modified))

	found := listSessions(t)

	if len(found) != 1 || found[0].Name != "cli-2" || found[0].Repository != "storefront" {
		t.Fatalf("sessions = %+v", found)
	}
}

func TestSessionsAreBusyOnlyWhileATurnIsOpenInARecentlyChangedFile(t *testing.T) {
	fake := installFakeCodex(t)
	started := now.Add(-2 * time.Hour)
	recent := now.Add(-time.Minute)
	stale := now.Add(-time.Hour)
	fake.writeRollout(t, "open", recent, metaRecord("open", "cli", "/work/operator", "main", "", started), eventRecord("task_started", started))
	fake.writeRollout(t, "closed", recent, metaRecord("closed", "cli", "/work/operator", "main", "", started), eventRecord("task_started", started), eventRecord("task_complete", recent))
	fake.writeRollout(t, "abandoned", stale, metaRecord("abandoned", "cli", "/work/operator", "main", "", started), eventRecord("task_started", started))

	found := listSessions(t)

	statuses := map[string]agentsessions.Status{}
	for _, session := range found {
		statuses[session.ID] = session.Status
	}
	expected := map[string]agentsessions.Status{"open": agentsessions.StatusBusy, "closed": agentsessions.StatusIdle, "abandoned": agentsessions.StatusIdle}
	if !maps.Equal(statuses, expected) {
		t.Fatalf("statuses = %v, expected %v", statuses, expected)
	}
}

func TestSendQueuesTheMessageOnTheSessionsThread(t *testing.T) {
	fake := installFakeCodex(t)

	err := provider{}.Send(agentsessions.Session{ID: "cli-1", Name: "Fix the sign-in form"}, "Please rename the helper.")

	expected := []string{"codex", "queue", "--thread", "cli-1", "--message", "Please rename the helper."}
	if err != nil || len(fake.commands) != 1 || !slices.Equal(fake.commands[0], expected) {
		t.Fatalf("commands = %q, error = %v, expected %q", fake.commands, err, expected)
	}
}

func TestSessionsAreLimitedUntilTheResetOfTheWindowThatIsFullWhileTheTurnEndedOnTheLimit(t *testing.T) {
	fake := installFakeCodex(t)
	started := now.Add(-2 * time.Hour)
	latest := now.Add(-time.Minute)
	weeklyReset := now.Add(72 * time.Hour)
	hourlyReset := now.Add(time.Hour)
	fake.writeRollout(t, "limited", latest,
		metaRecord("limited", "cli", "/work/operator", "main", "", started),
		eventRecord("task_started", started),
		errorRecord("usage_limit_reached", latest),
		tokenCountRecord("primary", latest,
			map[string]any{"used_percent": 100.0, "window_minutes": 10080, "resets_at": weeklyReset.Unix()},
			map[string]any{"used_percent": 20.0, "window_minutes": 300, "resets_at": hourlyReset.Unix()}))

	found := listSessions(t)

	if len(found) != 1 || !found[0].Limited || !found[0].LimitedUntil.Equal(weeklyReset) || found[0].Directory != "/work/operator" {
		t.Fatalf("sessions = %+v, expected limited until %v", found, weeklyReset)
	}
}

func TestSessionsAreLimitedByATokenCountThatNamesTheLimitReachedWithoutAnErrorEvent(t *testing.T) {
	fake := installFakeCodex(t)
	started := now.Add(-2 * time.Hour)
	reset := now.Add(time.Hour)
	fake.writeRollout(t, "limited", now,
		metaRecord("limited", "cli", "/work/operator", "main", "", started),
		eventRecord("task_started", started),
		tokenCountRecord("primary", now, map[string]any{"used_percent": 100.0, "window_minutes": 300, "resets_at": reset.Unix()}))

	found := listSessions(t)

	if len(found) != 1 || !found[0].Limited || !found[0].LimitedUntil.Equal(reset) {
		t.Fatalf("sessions = %+v, expected limited until %v", found, reset)
	}
}

func TestSessionsAreNotLimitedOnceANewTurnStartsAfterTheLimit(t *testing.T) {
	fake := installFakeCodex(t)
	started := now.Add(-2 * time.Hour)
	fake.writeRollout(t, "resumed", now,
		metaRecord("resumed", "cli", "/work/operator", "main", "", started),
		eventRecord("task_started", started),
		errorRecord("usage_limit_reached", started.Add(time.Minute)),
		tokenCountRecord("primary", started.Add(time.Minute), map[string]any{"used_percent": 100.0, "resets_at": now.Add(time.Hour).Unix()}),
		eventRecord("task_started", now))

	found := listSessions(t)

	if len(found) != 1 || found[0].Limited || !found[0].LimitedUntil.IsZero() {
		t.Fatalf("sessions = %+v", found)
	}
}

func TestSessionsTakeTheLastReplyFromTheCompletedTurnAndFromTheLastAgentMessageOtherwise(t *testing.T) {
	fake := installFakeCodex(t)
	started := now.Add(-2 * time.Hour)
	completed := now.Add(-time.Hour)
	partial := now.Add(-time.Minute)
	fake.writeRollout(t, "finished", now,
		metaRecord("finished", "cli", "/work/operator", "main", "", started),
		eventRecord("task_started", started),
		messageRecord("assistant", "Working on it.", started.Add(time.Minute)),
		rolloutRecord("event_msg", completed, map[string]any{"type": "task_complete", "last_agent_message": "All done."}))
	fake.writeRollout(t, "midway", now,
		metaRecord("midway", "cli", "/work/operator", "main", "", started),
		eventRecord("task_started", started),
		messageRecord("assistant", "Halfway there.", partial))

	replies := map[string]agentsessions.Reply{}
	for _, session := range listSessions(t) {
		replies[session.ID] = session.LastReply
	}

	if reply := replies["finished"]; reply.Text != "All done." || !reply.At.Equal(completed.Truncate(time.Millisecond)) {
		t.Fatalf("finished reply = %+v", reply)
	}
	if reply := replies["midway"]; reply.Text != "Halfway there." || !reply.At.Equal(partial.Truncate(time.Millisecond)) {
		t.Fatalf("midway reply = %+v", reply)
	}
}
