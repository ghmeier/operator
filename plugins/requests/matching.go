package requests

import (
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

func (request Request) IsNamedIn(repository, text string) bool {
	if request.Key == "" {
		return false
	}
	if !containsWholeWord(strings.ToLower(text), strings.ToLower(request.Key)) {
		return false
	}
	return request.KeyRepository == "" || sameRepository(request.KeyRepository, repository)
}

func containsWholeWord(text, word string) bool {
	for from := 0; ; {
		found := strings.Index(text[from:], word)
		if found < 0 {
			return false
		}
		start := from + found
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[start+len(word):])
		if !isWordCharacter(before) && !isWordCharacter(after) {
			return true
		}
		from = start + 1
	}
}

func isWordCharacter(character rune) bool {
	return unicode.IsLetter(character) || unicode.IsDigit(character)
}

func sameRepository(first, second string) bool {
	if !strings.Contains(first, "/") || !strings.Contains(second, "/") {
		return path.Base(first) == path.Base(second)
	}
	return first == second
}
