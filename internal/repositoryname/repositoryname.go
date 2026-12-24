package repositoryname

import (
	"path"
	"regexp"
	"strings"
)

var partPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func Same(first, second string) bool {
	if !strings.Contains(first, "/") || !strings.Contains(second, "/") {
		return strings.EqualFold(path.Base(first), path.Base(second))
	}
	return strings.EqualFold(first, second)
}

func FromRemoteAddress(address string) (string, bool) {
	var repositoryPath string
	if _, rest, hasScheme := strings.Cut(address, "://"); hasScheme {
		host, afterHost, _ := strings.Cut(rest, "/")
		if host == "" {
			return "", false
		}
		repositoryPath = afterHost
	} else {
		host, afterHost, hasColon := strings.Cut(address, ":")
		if !hasColon || host == "" || strings.Contains(host, "/") {
			return "", false
		}
		repositoryPath = afterHost
	}
	parts := strings.Split(strings.TrimSuffix(strings.Trim(repositoryPath, "/"), ".git"), "/")
	if len(parts) < 2 {
		return "", false
	}
	owner, name := parts[len(parts)-2], parts[len(parts)-1]
	if !partPattern.MatchString(owner) || !partPattern.MatchString(name) {
		return "", false
	}
	return owner + "/" + name, true
}
