BINARY=byz-fetch

.PHONY: build run tidy

tidy:
	go mod tidy

build:
	CGO_ENABLED=0 go build -o $(BINARY) .

run: build
	./$(BINARY)
