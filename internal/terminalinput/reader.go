package terminalinput

import (
	"bytes"
	"os"
	"unicode/utf8"
)

const reserve = 64

// Bubble Tea and its cancelreader need the descriptor, the name, and the other file methods.
type Reader struct {
	*os.File
}

func NewReader(file *os.File) *Reader {
	return &Reader{File: file}
}

// Bubble Tea misparses sequences and characters split across reads. Bytes can't be held for
// the next Read: cancelreader first waits for new input on the descriptor.
func (reader *Reader) Read(buffer []byte) (int, error) {
	if len(buffer) <= reserve {
		return reader.File.Read(buffer)
	}
	limit := len(buffer) - reserve
	length, err := reader.File.Read(buffer[:limit])
	if err != nil {
		return length, err
	}
	filled := length == limit
	for length < len(buffer) && unfinished(buffer[:length], filled) {
		read, err := reader.File.Read(buffer[length : length+1])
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
	tail := data[max(bytes.LastIndexByte(data, '\x1b'), 0):]
	control := unfinishedControlSequence(tail)
	if control && bytes.HasPrefix(tail, []byte("\x1b[<")) {
		return true
	}
	return filled && (control || string(tail) == "\x1b" || string(tail) == "\x1bO" || unfinishedCharacter(data))
}

func unfinishedControlSequence(tail []byte) bool {
	parameters, found := bytes.CutPrefix(tail, []byte("\x1b["))
	return found && !bytes.ContainsFunc(parameters, func(character rune) bool {
		return character < 0x20 || character > 0x3f
	})
}

func unfinishedCharacter(data []byte) bool {
	for start := len(data) - 1; start >= 0 && start >= len(data)-utf8.UTFMax; start-- {
		if utf8.RuneStart(data[start]) {
			return !utf8.FullRune(data[start:])
		}
	}
	return false
}
