.PHONY: build test fmt vet

build:
	go build -o bin/vramhound ./cmd/vramhound

test:
	go test ./...

fmt:
	gofmt -w cmd internal

vet:
	go vet ./...
