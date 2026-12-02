BINARY=bin/telecom-readiness

.PHONY: build test vet fmt-check check clean run-demo run-example run-example-md

build:
	go build -o $(BINARY) .

test:
	go test ./...

vet:
	go vet ./...

fmt-check:
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)

check: fmt-check vet test

clean:
	rm -rf bin/

run-demo: build
	./$(BINARY) scan --demo

run-example: build
	./$(BINARY) scan --inventory examples/inventory.json

run-example-md: build
	./$(BINARY) scan --inventory examples/inventory.json --format markdown
