package requests

import (
	"github.com/ghmeier/operator/internal/repositoryname"
	"github.com/ghmeier/operator/internal/wholeword"
)

func (request Request) IsNamedIn(repository, text string) bool {
	if !wholeword.Contains(text, request.Key) {
		return false
	}
	return request.KeyRepository == "" || repositoryname.Same(request.KeyRepository, repository)
}

func MentionedIn(repository, text string, listed []Request) []Request {
	mentions := func(name string) bool { return wholeword.Contains(text, name) }
	var mentioned []Request
	for _, request := range listed {
		sameRepository := request.KeyRepository == "" || repositoryname.Same(request.KeyRepository, repository)
		if mentions(request.ID) || mentions(request.URL) || sameRepository && (mentions(request.Key) || mentions(request.ShortID)) {
			mentioned = append(mentioned, request)
		}
	}
	return mentioned
}
