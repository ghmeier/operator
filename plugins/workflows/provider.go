package workflows

import "github.com/ghmeier/operator/internal/registry"

type Provider interface {
	Runs(query RunQuery) ([]Run, error)
	Workflows(repository Repository) ([]Workflow, error)
	LatestRuns(repository Repository) (map[string]Run, error)
	LatestRun(workflow Workflow) (Run, bool, error)
	Run(run Run) (Run, error)
	Jobs(run Run) ([]Job, error)
	JobLog(run Run, job Job) ([]LogLine, error)
	MergeQueue(repository Repository) ([]QueueEntry, error)
	StartWorkflow(workflow Workflow, branch string, inputs map[string]string) error
	Rerun(run Run, failedOnly bool) error
}

type ProviderFactory func(repositories []Repository) (Provider, error)

var providers = registry.New[ProviderFactory](pluginName, "provider", "workflow provider")

func RegisterProvider(name string, factory ProviderFactory) {
	providers.Register(name, factory)
}

func newProvider(name string, repositories []Repository) (Provider, error) {
	factory, err := providers.Lookup(name)
	if err != nil {
		return nil, err
	}
	return factory(repositories)
}
