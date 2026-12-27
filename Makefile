.PHONY: generate test build-now run-now clean

generate:
	templ generate

test: generate
	go test -v -count=1 ./...

build-now: generate
	mkdir -p bin
	CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/polaris-now ./apps/now

run-now: generate
	go run ./apps/now

clean:
	rm -rf bin/
