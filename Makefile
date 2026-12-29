.PHONY: all web build test run
all: web build
web:
	cd web && npm ci --include=dev && npm run build
build:
	CGO_ENABLED=0 go build -trimpath -o studio ./cmd/studio
test:
	go vet ./... && go test -race ./...
	cd web && npm test
run: all
	./studio
