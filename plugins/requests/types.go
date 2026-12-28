package requests

import (
	"fmt"
	"time"
)

type Request struct {
	ID            string
	URL           string
	Key           string
	KeyRepository string
	ShortID       string
	Repository    string
	Branch        string
	Title         string
	Body          string
	Type          string
	Status        string
	Owners        []string
	Labels        []string
	Updated       time.Time
}

type Row struct {
	Request  Request
	Checkout string
}

func (row Row) Key() string { return row.Request.URL }

func (row Row) MessagePrefill() string {
	request := row.Request
	text := fmt.Sprintf("About request %s\n%s\nRepository: %s\n", request.ID, request.URL, request.Repository)
	if request.Status != "" {
		text += "Status: " + request.Status + "\n"
	}
	return text + "\n"
}
