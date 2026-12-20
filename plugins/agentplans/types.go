package agentplans

import "fmt"

type Doc struct {
	File               string
	Type               string
	Title              string
	Status             string
	Tags               []string
	Created            string
	Author             string
	Updated            string
	Pinned             bool
	Links              []Link
	PullRequestNumbers []int
	Path               string
}

type Link struct {
	Branch string
	Commit string
}

type Row struct {
	Repository string
	Checkout   string
	Path       string
	Location   string
	Doc        Doc
	Statuses   []string
}

func (row Row) Key() string { return row.Repository + "/" + row.Doc.File }

func (row Row) markedTitle() string {
	if row.Doc.Pinned {
		return "📌 " + row.Doc.Title
	}
	return row.Doc.Title
}

func (row Row) MessagePrefill() string {
	text := fmt.Sprintf("About %s: %s\nFile: %s\nRepository: %s\n", row.Doc.Type, row.Doc.Title, row.Location, row.Repository)
	if row.Doc.Status != "" {
		text += "Status: " + row.Doc.Status + "\n"
	}
	return text + "\n"
}
