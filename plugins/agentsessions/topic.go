package agentsessions

import (
	"fmt"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/plugins/agentplans"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

type topic struct {
	opening string
	tag     string
}

func pullRequestTopic(row plugin.Row) topic {
	pullRequest := row.(pullrequests.Row).PullRequest
	return topic{opening: pullRequest.MessagePrefill(), tag: fmt.Sprintf("[PR #%d]", pullRequest.Number)}
}

func documentTopic(row plugin.Row) topic {
	return topic{opening: row.(agentplans.Row).MessagePrefill()}
}
