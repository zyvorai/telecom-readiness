BINARY=bin/telecom-readiness

.PHONY: build clean run-demo

build:
	go build -o $(BINARY) .

clean:
	rm -rf bin/

run-demo: build
	./$(BINARY) scan --demo
