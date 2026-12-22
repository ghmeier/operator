package repositoryname

import (
	"path"
	"strings"
)

func Same(first, second string) bool {
	if !strings.Contains(first, "/") || !strings.Contains(second, "/") {
		return strings.EqualFold(path.Base(first), path.Base(second))
	}
	return strings.EqualFold(first, second)
}
