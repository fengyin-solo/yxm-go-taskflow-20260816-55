.PHONY: build test vet fmt run clean

BINARY := bin/taskflow

build:
	go build -o $(BINARY) ./cmd/taskflow

test:
	go test -race -count=1 ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

run:
	go run ./cmd/taskflow

clean:
	rm -rf bin taskflow-data.json taskflow-data.json.projects
