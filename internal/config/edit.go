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

type Changes struct {
	Plugins      []string
	Repositories []RepositoryEntry
	MCPAddress   string
}

func (changes Changes) Lines() string {
	var lines []string
	if changes.Plugins != nil {
		lines = append(lines, "Above the first [table], make plugins read: plugins = "+tomlValue(changes.Plugins))
	}
	if changes.Repositories != nil {
		lines = append(lines, "Above the first [table], make repositories read: repositories = "+repositoryList(changes.Repositories))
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
	if changes.Repositories != nil {
		if edited, err = setRepositories(edited, expected, changes.Repositories); err != nil {
			return "", err
		}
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

func tomlValue(value any) string {
	var encoded bytes.Buffer
	_ = toml.NewEncoder(&encoded).Encode(map[string]any{"value": value})
	return strings.TrimSuffix(strings.TrimPrefix(encoded.String(), "value = "), "\n")
}

func entryText(entry RepositoryEntry) string {
	if entry.Remote == "" {
		return tomlValue(entry.Written())
	}
	return fmt.Sprintf("{ path = %s, remote = %s }", tomlValue(entry.Directory), tomlValue(entry.Remote))
}

func repositoryList(entries []RepositoryEntry) string {
	texts := make([]string, len(entries))
	for index, entry := range entries {
		texts[index] = entryText(entry)
	}
	return "[" + strings.Join(texts, ", ") + "]"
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

func prependAssignment(text, key, value string) string {
	return key + " = " + value + lineBreakOf(text) + text
}

func listNamed(text, key string) (list assignedValue, present bool, err error) {
	list, present = outlineOf(text).values[key]
	if present && !strings.HasPrefix(text[list.start:], "[") {
		return list, true, fmt.Errorf("%s is not written as a list in brackets", key)
	}
	return list, present, nil
}

func entryValue(entry string) any {
	decoded, _ := decodeTables("value = " + entry)
	return decoded["value"]
}

func setPlugins(text string, plugins []string) (string, error) {
	list, present, err := listNamed(text, "plugins")
	switch {
	case err != nil:
		return "", err
	case !present:
		return prependAssignment(text, "plugins", tomlValue(plugins)), nil
	}
	text = removeEntries(text, "plugins", func(value any) bool {
		name, _ := value.(string)
		return !slices.Contains(plugins, name)
	})
	list = outlineOf(text).values["plugins"]
	var kept []any
	for _, entry := range list.entries {
		kept = append(kept, entryValue(text[entry.start:entry.end]))
	}
	for _, name := range plugins {
		if !slices.Contains(kept, any(name)) {
			text = appendEntry(text, outlineOf(text).values["plugins"], tomlValue(name))
		}
	}
	return text, nil
}

func setRepositories(text string, expected map[string]any, wanted []RepositoryEntry) (string, error) {
	_, present, err := listNamed(text, "repositories")
	if err != nil {
		return "", err
	}
	entries, err := repositoriesFrom(expected["repositories"])
	if err != nil {
		return "", err
	}

	list := []any{}
	var added []RepositoryEntry
	for _, entry := range wanted {
		if slices.Contains(entries, entry) {
			continue
		}
		added = append(added, entry)
		list = append(list, entryValue(entryText(entry)))
	}
	listed := asList(expected["repositories"])
	for index, entry := range entries {
		if slices.Contains(wanted, entry) {
			list = append(list, listed[index])
		}
	}
	if _, listedBefore := expected["repositories"]; listedBefore || len(added) > 0 {
		expected["repositories"] = list
	}

	text = removeEntries(text, "repositories", func(value any) bool {
		entry, err := repositoryFrom(0, value)
		return err == nil && !slices.Contains(wanted, entry)
	})
	switch {
	case len(added) == 0:
		return text, nil
	case !present:
		return prependAssignment(text, "repositories", repositoryList(added)), nil
	}
	texts := make([]string, len(added))
	for index, entry := range added {
		texts[index] = entryText(entry)
	}
	return prependEntries(text, outlineOf(text).values["repositories"], texts), nil
}

func removeEntries(text, key string, unwanted func(value any) bool) string {
	for {
		list := outlineOf(text).values[key]
		index := slices.IndexFunc(list.entries, func(entry listEntry) bool { return unwanted(entryValue(text[entry.start:entry.end])) })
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
