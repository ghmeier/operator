VERSION := $(shell git describe --tags --always --dirty)

install:
	scripts/prepare-glamour.sh
	go build -modfile=.build/go.mod -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o $(HOME)/.local/bin/opr .

test:
	go test -race ./...

lint:
	go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
