package github

import (
	"fmt"
	"testing"

	"github.com/ghmeier/operator/plugins/pullrequests"
)

func TestCIStatesLeaveOutTheIgnoredStatuses(t *testing.T) {
	for _, example := range []struct {
		name, checkRuns, statuses, ignored string
		expected                           pullrequests.CIState
	}{
		{"only an ignored status is pending", `{"state": "SUCCESS", "count": 3}`, `{"state": "PENDING", "count": 1}`, `"ignored0": {"state": "PENDING"}, "ignored1": null`, pullrequests.CIStatePassing},
		{"both ignored statuses are pending", `{"state": "SUCCESS", "count": 3}`, `{"state": "PENDING", "count": 2}`, `"ignored0": {"state": "PENDING"}, "ignored1": {"state": "PENDING"}`, pullrequests.CIStatePassing},
		{"another status is pending", `{"state": "SUCCESS", "count": 3}`, `{"state": "PENDING", "count": 2}`, `"ignored0": {"state": "PENDING"}`, pullrequests.CIStateRunning},
		{"a check is running", `{"state": "SKIPPED", "count": 1}, {"state": "IN_PROGRESS", "count": 1}, {"state": "SUCCESS", "count": 1}`, `{"state": "PENDING", "count": 1}`, `"ignored0": {"state": "PENDING"}`, pullrequests.CIStateRunning},
		{"a check failed", `{"state": "IN_PROGRESS", "count": 1}, {"state": "FAILURE", "count": 1}`, `{"state": "SUCCESS", "count": 1}`, `"ignored0": {"state": "SUCCESS"}`, pullrequests.CIStateFailing},
		{"nothing else ran", ``, `{"state": "PENDING", "count": 1}`, `"ignored0": {"state": "PENDING"}`, pullrequests.CIStateNone},
		{"no ignored status was posted", ``, ``, `"ignored0": null`, pullrequests.CIStateRunning},
	} {
		stubShell(t, fmt.Sprintf(`{"data": {"repository": {"pullRequests": {"nodes": [{"url": "first", "commits": {"nodes": [{"commit": {
		  "statusCheckRollup": {"state": "PENDING", "contexts": {"checkRunCountsByState": [%s], "statusContextCountsByState": [%s]}},
		  "status": {%s}
		}}]}}]}}}}`, example.checkRuns, example.statuses, example.ignored))
		github := providerFor(storefront)
		github.ignoredStatuses = []string{"approvals", "release-freeze"}

		states, err := github.CIStates(storefront)

		if err != nil || states["first"] != example.expected {
			t.Errorf("%s: state = %v, err = %v, expected %v", example.name, states["first"], err, example.expected)
		}
	}
}
