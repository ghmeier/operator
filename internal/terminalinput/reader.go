package terminalinput

import (
	"bytes"
	"os"
	"unicode/utf8"
)

const reserve = 64

// Reader is the terminal's file with reads that stay whole. It embeds the file because Bubble
// Tea and its cancelreader need the descriptor, the name, and the other file methods.
type Reader struct {
	*os.File
}

func NewReader(file *os.File) *Reader {
	return &Reader{File: file}
}

// Bubble Tea misparses sequences and characters split across reads. Bytes can't be held for
// the next Read: cancelreader first waits for new input on the descriptor.
func (r *Reader) Read(buffer []byte) (int, error) {
	if len(buffer) <= reserve {
		return r.File.Read(buffer)
	}
	limit := len(buffer) - reserve
	length, err := r.File.Read(buffer[:limit])
	if err != nil {
		return length, err
	}
	filled := length == limit
	for length < len(buffer) && unfinished(buffer[:length], filled) {
		read, err := r.File.Read(buffer[length : length+1])
		length += read
		if err != nil {
			break
		}
	}
	return length, nil
}

// A read that did not fill its limit took everything that was waiting, so a lone escape or
// "\x1b[" at its end is a key the person pressed, and waiting for more would block it.
func unfinished(data []byte, filled bool) bool {
	var tail []byte
	if escape := bytes.LastIndexByte(data, '\x1b'); escape >= 0 {
		tail = data[escape:]
	}
	if bytes.HasPrefix(tail, []byte("\x1b[<")) && unfinishedControlSequence(tail) {
		return true
	}
	if !filled {
		return false
	}
	switch {
	case string(tail) == "\x1b", string(tail) == "\x1bO":
		return true
	case bytes.HasPrefix(tail, []byte("\x1b[")) && unfinishedControlSequence(tail):
		return true
	}
	return unfinishedCharacter(data)
}

func unfinishedControlSequence(sequence []byte) bool {
	for _, character := range sequence[len("\x1b["):] {
		if character < 0x20 || character > 0x3f {
			return false
		}
	}
	return true
}

func unfinishedCharacter(data []byte) bool {
	for start := len(data) - 1; start >= 0 && start >= len(data)-utf8.UTFMax; start-- {
		if utf8.RuneStart(data[start]) {
			return !utf8.FullRune(data[start:])
		}
	}
	return false
}
