.PHONY: build
build:
	go build -o bin/snapper .

.PHONY: test
test:
	go test -v -race ./... -timeout 30s
