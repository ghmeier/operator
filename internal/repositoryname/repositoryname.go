package repositoryname

import (
	"path"
	"strings"
)

func Same(first, second string) bool {
	if !strings.Contains(first, "/") || !strings.Contains(second, "/") {
		return path.Base(first) == path.Base(second)
	}
	return first == second
}
