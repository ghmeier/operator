package config

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

const PlaceholderRepository = "your-organization/your-repository"

const byteOrderMark = "\ufeff"

type Replacement struct{ From, To string }

type Changes struct {
	Plugins             []string
	Repositories        []string
	Replacements        []Replacement
	RemovedRepositories []string
	MCPAddress          string
}

func (changes Changes) Lines() string {
	var lines []string
	if changes.Plugins != nil {
		lines = append(lines, "Above the first [table], make plugins read: plugins = "+tomlValue(changes.Plugins))
	}
	for _, removed := range changes.RemovedRepositories {
		lines = append(lines, fmt.Sprintf("In repositories, take out the entry for %s.", tomlValue(removed)))
	}
	for _, replacement := range changes.Replacements {
		lines = append(lines, fmt.Sprintf("In repositories, replace %s with %s.", tomlValue(replacement.From), tomlValue(replacement.To)))
	}
	if len(changes.Repositories) > 0 {
		added := strings.Join(quotedValues(changes.Repositories), ", ")
		lines = append(lines, fmt.Sprintf("Add %s to the list in repositories, above the first [table]; write that line if there is none.", added))
	}
	if changes.MCPAddress != "" {
		lines = append(lines, fmt.Sprintf("Under [mcp], set address = %s; add [mcp] at the end of the file if it is not there.", tomlValue(changes.MCPAddress)))
	}
	return strings.Join(lines, "\n")
}

func Edit(text string, changes Changes) (string, error) {
	unmarked, marked := strings.CutPrefix(text, byteOrderMark)
	edited, err := editUnmarked(unmarked, changes)
	if err != nil {
		return "", err
	}
	if marked {
		edited = byteOrderMark + edited
	}
	return edited, nil
}

func editUnmarked(text string, changes Changes) (string, error) {
	expected, err := decodeTables(text)
	if err != nil {
		return "", err
	}
	edited := text
	if len(changes.RemovedRepositories) > 0 {
		if edited, err = removeRepositories(edited, expected, changes.RemovedRepositories); err != nil {
			return "", err
		}
	}
	listed := asList(expected["repositories"])
	placeholderOnly := len(listed) == 1 && listed[0] == PlaceholderRepository
	if len(changes.Repositories) > 0 || len(changes.Replacements) > 0 || placeholderOnly {
		if edited, err = editRepositories(edited, changes, placeholderOnly); err != nil {
			return "", err
		}
		if placeholderOnly {
			listed = nil
		}
		for _, replacement := range changes.Replacements {
			isReplaced := func(entry any) bool { return writtenAs(entry) == replacement.From }
			if index := slices.IndexFunc(listed, isReplaced); index >= 0 {
				listed[index] = replacement.To
			}
		}
		expected["repositories"] = append(anyList(changes.Repositories), listed...)
	}
	if changes.Plugins != nil {
		if edited, err = setPlugins(edited, changes.Plugins); err != nil {
			return "", err
		}
		expected["plugins"] = anyList(changes.Plugins)
	}
	if changes.MCPAddress != "" {
		edited = setMCPAddress(edited, changes.MCPAddress)
		table, present := expected["mcp"].(map[string]any)
		if !present {
			table = map[string]any{}
			expected["mcp"] = table
		}
		table["address"] = changes.MCPAddress
	}

	result, err := decodeTables(edited)
	if err != nil {
		return "", fmt.Errorf("the result would not be valid: %w", err)
	}
	if !reflect.DeepEqual(result, expected) {
		return "", errors.New("the edit would change more than what was asked")
	}
	if _, err := parse(edited); err != nil {
		return "", err
	}
	return edited, nil
}

func decodeTables(text string) (map[string]any, error) {
	tables := map[string]any{}
	_, err := toml.Decode(text, &tables)
	// The decoder gives a list that holds only tables another type than a list with any text in it.
	if list := asList(tables["repositories"]); list != nil {
		tables["repositories"] = list
	}
	return tables, err
}

func writtenAs(repositoryEntry any) string {
	if table, ok := repositoryEntry.(map[string]any); ok {
		repositoryEntry = table["path"]
	}
	written, _ := repositoryEntry.(string)
	return written
}

func removeRepositories(text string, expected map[string]any, removed []string) (string, error) {
	unwanted := func(entry any) bool { return slices.Contains(removed, writtenAs(entry)) }
	if _, _, err := listNamed(text, "repositories"); err != nil {
		return "", err
	}
	if listed, present := expected["repositories"]; present {
		expected["repositories"] = slices.DeleteFunc(asList(listed), unwanted)
	}
	return removeEntries(text, "repositories", unwanted), nil
}

func asList(value any) []any {
	switch typed := value.(type) {
	case []any:
		return typed
	case []map[string]any:
		return anyList(typed)
	}
	return nil
}

func anyList[Element any](elements []Element) []any {
	list := make([]any, len(elements))
	for index, element := range elements {
		list[index] = element
	}
	return list
}

func quotedValues(values []string) []string {
	quoted := make([]string, len(values))
	for index, value := range values {
		quoted[index] = tomlValue(value)
	}
	return quoted
}

func tomlValue(value any) string {
	var encoded bytes.Buffer
	_ = toml.NewEncoder(&encoded).Encode(map[string]any{"value": value})
	return strings.TrimSuffix(strings.TrimPrefix(encoded.String(), "value = "), "\n")
}

type span struct{ start, end int }

type listEntry struct {
	span
	comma int
}

type assignedValue struct {
	span
	entries []listEntry
}

type outline struct {
	values    map[string]assignedValue
	tableEnds map[string]int
}

var (
	headerPattern     = regexp.MustCompile(`^[ \t]*(\[\[?)([^\]]*)\]`)
	assignmentPattern = regexp.MustCompile(`^[ \t]*([^=#\[\s][^=]*?)[ \t]*=[ \t]*`)
	keyDecoration     = strings.NewReplacer(`"`, "", `'`, "", " ", "", "\t", "")
)

func outlineOf(text string) outline {
	found := outline{values: map[string]assignedValue{}, tableEnds: map[string]int{}}
	table := ""
	for offset := 0; offset < len(text); {
		lineEnd := endOfLine(text, offset)
		line := text[offset:lineEnd]
		if header := headerPattern.FindStringSubmatch(line); header != nil {
			table = keyDecoration.Replace(header[2])
			if header[1] == "[[" {
				table = header[1] + table
			}
			found.tableEnds[table] = lineEnd
		} else if assignment := assignmentPattern.FindStringSubmatchIndex(line); assignment != nil {
			name := keyDecoration.Replace(line[assignment[2]:assignment[3]])
			if table != "" {
				name = table + "." + name
			}
			value := scanValue(text, offset+assignment[1])
			found.values[name] = value
			offset = endOfLine(text, value.end)
			continue
		}
		offset = lineEnd
	}
	return found
}

func scanValue(text string, start int) assignedValue {
	found := assignedValue{span: span{start, start}}
	depth := 0
	unread := listEntry{span: span{-1, -1}, comma: -1}
	entry := unread
	keep := func(comma int) {
		if entry.start >= 0 {
			entry.comma = comma
			found.entries = append(found.entries, entry)
		}
		entry = unread
	}
	for offset := start; offset < len(text); {
		next := offset + 1
		switch character := text[offset]; character {
		case ' ', '\t', '\r':
		case '\n':
			if depth == 0 {
				return found
			}
		case '#':
			if depth == 0 {
				return found
			}
			next = endOfLine(text, offset)
		default:
			if character == '"' || character == '\'' {
				next = endOfString(text, offset)
			}
			if character == ']' || character == '}' {
				depth--
				if depth == 0 {
					keep(-1)
				}
			}
			switch {
			case depth == 1 && character == ',':
				keep(offset)
			case depth >= 1:
				if entry.start < 0 {
					entry.start = offset
				}
				entry.end = next
			}
			if character == '[' || character == '{' {
				depth++
			}
			found.end = next
		}
		offset = next
	}
	return found
}

func endOfString(text string, start int) int {
	quote := text[start]
	delimiter := text[start : start+1]
	if triple := strings.Repeat(delimiter, 3); strings.HasPrefix(text[start:], triple) {
		delimiter = triple
	}
	for offset := start + len(delimiter); offset < len(text); offset++ {
		switch {
		case quote == '"' && text[offset] == '\\':
			offset++
		case strings.HasPrefix(text[offset:], delimiter):
			end := offset + len(delimiter)
			for len(delimiter) == 3 && end < len(text) && text[end] == quote {
				end++
			}
			return end
		}
	}
	return len(text)
}

func endOfLine(text string, offset int) int {
	if newline := strings.IndexByte(text[offset:], '\n'); newline >= 0 {
		return offset + newline + 1
	}
	return len(text)
}

func startOfLine(text string, offset int) int {
	return strings.LastIndexByte(text[:offset], '\n') + 1
}

func isBlank(text string) bool {
	return strings.Trim(text, " \t") == ""
}

func lineBreakOf(text string) string {
	if strings.Contains(text, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func replace(text string, replaced span, with string) string {
	return text[:replaced.start] + with + text[replaced.end:]
}

func insert(text string, position int, added string) string {
	return replace(text, span{position, position}, added)
}

func prependAssignment(text, key string, value []string) string {
	return key + " = " + tomlValue(value) + lineBreakOf(text) + text
}

func listNamed(text, key string) (list assignedValue, present bool, err error) {
	list, present = outlineOf(text).values[key]
	if present && !strings.HasPrefix(text[list.start:], "[") {
		return list, true, fmt.Errorf("%s is not written as a list in brackets", key)
	}
	return list, present, nil
}

func entryValue(text string, entry listEntry) any {
	// The entry is a piece of a list that has already been decoded.
	decoded, _ := decodeTables("value = " + text[entry.start:entry.end])
	return decoded["value"]
}

func setPlugins(text string, plugins []string) (string, error) {
	list, present, err := listNamed(text, "plugins")
	switch {
	case err != nil:
		return "", err
	case !present:
		return prependAssignment(text, "plugins", plugins), nil
	}
	text = removeEntries(text, "plugins", func(value any) bool {
		name, _ := value.(string)
		return !slices.Contains(plugins, name)
	})
	list = outlineOf(text).values["plugins"]
	var kept []any
	for _, entry := range list.entries {
		kept = append(kept, entryValue(text, entry))
	}
	for _, name := range plugins {
		if !slices.Contains(kept, any(name)) {
			text = appendEntry(text, outlineOf(text).values["plugins"], tomlValue(name))
		}
	}
	return text, nil
}

func editRepositories(text string, changes Changes, placeholderOnly bool) (string, error) {
	list, present, err := listNamed(text, "repositories")
	switch {
	case err != nil:
		return "", err
	case !present:
		return prependAssignment(text, "repositories", changes.Repositories), nil
	}
	for _, replacement := range changes.Replacements {
		list = outlineOf(text).values["repositories"]
		for _, entry := range list.entries {
			if writtenAs(entryValue(text, entry)) == replacement.From {
				text = replace(text, entry.span, tomlValue(replacement.To))
				break
			}
		}
	}
	list = outlineOf(text).values["repositories"]
	added := quotedValues(changes.Repositories)
	switch {
	case placeholderOnly && len(added) == 0:
		return removeEntry(text, list, 0), nil
	case placeholderOnly:
		text = replace(text, list.entries[0].span, added[0])
		for _, repository := range added[1:] {
			text = appendEntry(text, outlineOf(text).values["repositories"], repository)
		}
		return text, nil
	case len(added) > 0:
		return prependEntries(text, list, added), nil
	}
	return text, nil
}

func removeEntries(text, key string, unwanted func(value any) bool) string {
	for {
		list := outlineOf(text).values[key]
		index := slices.IndexFunc(list.entries, func(entry listEntry) bool { return unwanted(entryValue(text, entry)) })
		if index < 0 {
			return text
		}
		text = removeEntry(text, list, index)
	}
}

func removeEntry(text string, list assignedValue, index int) string {
	entry := list.entries[index]
	removed := entry.span
	if entry.comma >= 0 && strings.Contains(text[entry.end:entry.comma], "#") {
		return replace(replace(text, span{entry.comma, entry.comma + 1}, ""), entry.span, "")
	}
	if entry.comma >= 0 {
		removed.end = entry.comma + 1
	}
	removed.end = len(text) - len(strings.TrimLeft(text[removed.end:], " \t"))
	lineStart, lineEnd := startOfLine(text, removed.start), endOfLine(text, removed.end)
	switch {
	case isBlank(text[lineStart:removed.start]) && strings.TrimRight(text[removed.end:lineEnd], "\r\n") == "":
		removed = span{lineStart, lineEnd}
	case entry.comma < 0 && index > 0 && isBlank(text[list.entries[index-1].comma+1:entry.start]):
		removed = span{list.entries[index-1].comma, entry.end}
	}
	return replace(text, removed, "")
}

func appendEntry(text string, list assignedValue, added string) string {
	if len(list.entries) == 0 {
		return prependEntries(text, list, []string{added})
	}
	last := list.entries[len(list.entries)-1]
	listed := text[list.start:list.end]
	if !strings.Contains(listed, "\n") {
		return insert(text, last.end, ", "+added)
	}
	indentation := text[startOfLine(text, last.start):last.start]
	if !isBlank(indentation) {
		indentation = entryIndentation(listed)
	}
	line := lineBreakOf(text) + indentation + added
	after := last.comma + 1
	if last.comma < 0 {
		text = insert(text, last.end, ",")
		after = last.end + 1
	} else {
		line += ","
	}
	rest := text[after:endOfLine(text, after)]
	if trimmed := strings.TrimSpace(rest); trimmed == "" || strings.HasPrefix(trimmed, "#") {
		after += len(strings.TrimRight(rest, "\r\n"))
	}
	return insert(text, after, line)
}

func prependEntries(text string, list assignedValue, added []string) string {
	listed := text[list.start:list.end]
	if !strings.Contains(listed, "\n") {
		entries := strings.Join(added, ", ")
		if len(list.entries) > 0 {
			entries += ", "
		}
		return insert(text, list.start+1, entries)
	}

	lineBreak := lineBreakOf(text)
	indentation := entryIndentation(listed)
	var lines strings.Builder
	for _, entry := range added {
		lines.WriteString(lineBreak + indentation + entry + ",")
	}
	position := list.start + 1
	bracketLine := text[position:endOfLine(text, position)]
	if rest := strings.TrimSpace(bracketLine); rest == "" || strings.HasPrefix(rest, "#") {
		position += len(strings.TrimRight(bracketLine, "\r\n"))
	} else {
		lines.WriteString(lineBreak + indentation)
	}
	return insert(text, position, lines.String())
}

func entryIndentation(list string) string {
	for _, line := range strings.Split(list, "\n")[1:] {
		entry := strings.TrimLeft(line, " \t")
		if strings.TrimSpace(entry) != "" && !strings.HasPrefix(entry, "#") && !strings.HasPrefix(entry, "]") {
			return line[:len(line)-len(entry)]
		}
	}
	return "  "
}

func setMCPAddress(text, address string) string {
	found := outlineOf(text)
	if value, present := found.values["mcp.address"]; present {
		return replace(text, value.span, tomlValue(address))
	}
	lineBreak := lineBreakOf(text)
	line := "address = " + tomlValue(address) + lineBreak
	position, present := found.tableEnds["mcp"]
	if !present {
		position, line = len(text), lineBreak+"[mcp]"+lineBreak+line
	}
	if position > 0 && text[position-1] != '\n' {
		line = lineBreak + line
	}
	return insert(text, position, line)
}
