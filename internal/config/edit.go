package config

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

const PlaceholderRepository = "your-organization/your-repository"

type Changes struct {
	Plugins      []string
	Repositories []string
	MCPAddress   string
}

func (changes Changes) Lines() string {
	var lines []string
	if changes.Plugins != nil {
		lines = append(lines, "plugins = "+tomlValue(changes.Plugins))
	}
	if len(changes.Repositories) > 0 {
		lines = append(lines, "# Add these to the entries repositories already has:", "repositories = "+tomlValue(changes.Repositories))
	}
	if changes.MCPAddress != "" {
		lines = append(lines, "[mcp]", "address = "+tomlValue(changes.MCPAddress))
	}
	return strings.Join(lines, "\n")
}

func Edit(text string, changes Changes) (string, error) {
	expected, err := decodeTables(text)
	if err != nil {
		return "", err
	}
	edited := text
	listed := asList(expected["repositories"])
	placeholderOnly := len(listed) == 1 && listed[0] == PlaceholderRepository
	if len(changes.Repositories) > 0 || placeholderOnly {
		if edited, err = addRepositories(edited, changes.Repositories, placeholderOnly); err != nil {
			return "", err
		}
		if placeholderOnly {
			listed = nil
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
		if edited, err = setMCPAddress(edited, changes.MCPAddress); err != nil {
			return "", err
		}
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

type span struct{ start, end int }

type outline struct {
	values    map[string]span
	tableEnds map[string]int
}

var (
	headerPattern     = regexp.MustCompile(`^[ \t]*(\[\[?)([^\]]*)\]`)
	assignmentPattern = regexp.MustCompile(`^[ \t]*([^=#\[\s][^=]*?)[ \t]*=[ \t]*`)
	stringPattern     = regexp.MustCompile(`"(?:\\.|[^"\\])*"|'[^']*'`)
	keyDecoration     = strings.NewReplacer(`"`, "", `'`, "", " ", "", "\t", "")
)

func outlineOf(text string) (outline, error) {
	found := outline{values: map[string]span{}, tableEnds: map[string]int{}}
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
			value, next, ended := valueAt(text, offset+assignment[1])
			if !ended {
				return outline{}, fmt.Errorf("cannot tell where the value of %s ends", name)
			}
			found.values[name] = value
			offset = next
			continue
		}
		offset = lineEnd
	}
	return found, nil
}

func endOfLine(text string, offset int) int {
	if newline := strings.IndexByte(text[offset:], '\n'); newline >= 0 {
		return offset + newline + 1
	}
	return len(text)
}

func valueAt(text string, start int) (value span, next int, ended bool) {
	for end := start; end <= len(text); end++ {
		next = endOfLine(text, end)
		rest := strings.TrimLeft(text[end:next], " \t\r\n")
		if rest != "" && !strings.HasPrefix(rest, "#") {
			continue
		}
		if _, err := decodeTables("value = " + text[start:end]); err == nil {
			return span{start, start + len(strings.TrimRight(text[start:end], " \t\r\n"))}, next, true
		}
	}
	return span{}, 0, false
}

func replace(text string, replaced span, with string) string {
	return text[:replaced.start] + with + text[replaced.end:]
}

func prependAssignment(text, key string, value []string) string {
	return key + " = " + tomlValue(value) + "\n" + text
}

func setPlugins(text string, plugins []string) (string, error) {
	found, err := outlineOf(text)
	if err != nil {
		return "", err
	}
	value, present := found.values["plugins"]
	if !present {
		return prependAssignment(text, "plugins", plugins), nil
	}
	if strings.Contains(stringPattern.ReplaceAllString(text[value.start:value.end], ""), "#") {
		return "", errors.New("the plugins list has a comment in it, which rewriting it would lose")
	}
	return replace(text, value, tomlValue(plugins)), nil
}

func addRepositories(text string, repositories []string, replaceAll bool) (string, error) {
	found, err := outlineOf(text)
	if err != nil {
		return "", err
	}
	value, present := found.values["repositories"]
	switch {
	case !present:
		return prependAssignment(text, "repositories", repositories), nil
	case replaceAll:
		return replace(text, value, tomlValue(append([]string{}, repositories...))), nil
	}
	listed := text[value.start:value.end]
	if !strings.HasPrefix(listed, "[") {
		return "", errors.New("repositories is not written as a list in brackets")
	}
	quoted := make([]string, len(repositories))
	for index, repository := range repositories {
		quoted[index] = tomlValue(repository)
	}
	if !strings.Contains(listed, "\n") {
		entries := strings.Join(quoted, ", ")
		if strings.TrimSpace(listed[1:len(listed)-1]) != "" {
			entries += ", "
		}
		return replace(text, span{value.start + 1, value.start + 1}, entries), nil
	}

	lineBreak := "\n"
	if strings.Contains(listed, "\r\n") {
		lineBreak = "\r\n"
	}
	indentation := entryIndentation(listed)
	var added strings.Builder
	for _, entry := range quoted {
		added.WriteString(lineBreak + indentation + entry + ",")
	}
	position := value.start + 1
	bracketLine := text[position:endOfLine(text, position)]
	if rest := strings.TrimSpace(bracketLine); rest == "" || strings.HasPrefix(rest, "#") {
		position += len(strings.TrimRight(bracketLine, "\r\n"))
	} else {
		added.WriteString(lineBreak + indentation)
	}
	return replace(text, span{position, position}, added.String()), nil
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

func setMCPAddress(text, address string) (string, error) {
	found, err := outlineOf(text)
	if err != nil {
		return "", err
	}
	if value, present := found.values["mcp.address"]; present {
		return replace(text, value, tomlValue(address)), nil
	}
	line := "address = " + tomlValue(address) + "\n"
	position, present := found.tableEnds["mcp"]
	if !present {
		position, line = len(text), "\n[mcp]\n"+line
	}
	if position > 0 && text[position-1] != '\n' {
		line = "\n" + line
	}
	return replace(text, span{position, position}, line), nil
}
