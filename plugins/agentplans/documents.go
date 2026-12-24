package agentplans

import (
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/registry"
)

type Note struct {
	Hash    string
	Doc     string
	Author  string
	Written time.Time
	Text    string
}

type Documents interface {
	List(checkout string) ([]Doc, error)
	Types(checkout string) (map[string][]string, error)
	Notes(checkout, file string, limit int) ([]Note, error)
	SetStatus(checkout, file, status string) error
	Path(checkout string, doc Doc) string
	Directory() string
	FirstDocumentCommand() string
	Checks() []plugin.Check
}

type DocumentsSettings struct {
	Command []string
}

type DocumentsFactory func(settings DocumentsSettings) (Documents, error)

var documentsProviders = registry.New[DocumentsFactory](pluginName, "documents", "documents provider")

func RegisterDocuments(name string, factory DocumentsFactory) {
	documentsProviders.Register(name, factory)
}

func newDocuments(name string, settings DocumentsSettings) (Documents, error) {
	factory, err := documentsProviders.Lookup(name)
	if err != nil {
		return nil, err
	}
	return factory(settings)
}
