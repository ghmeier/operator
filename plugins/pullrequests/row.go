package pullrequests

type Row struct {
	PullRequest      PullRequest
	Viewer           string
	TeamMembers      []string
	RepositoryLabels []string
	Checkout         string
	AgentsMayChange  bool
	Tier             string
}

func (row Row) Key() string {
	return row.PullRequest.URL
}
