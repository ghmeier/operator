package requests

import "time"

type Request struct {
	ID            string
	URL           string
	Key           string
	KeyRepository string
	Repository    string
	Branch        string
	Title         string
	Body          string
	Type          string
	Status        string
	Labels        []string
	Updated       time.Time
}

type Row struct {
	Request  Request
	Checkout string
}

func (row Row) Key() string { return row.Request.URL }
