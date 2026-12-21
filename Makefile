NAME := traefik-home
RELEASE_TARGETS := linux/amd64 linux/arm64

.PHONY: build linux-amd64 linux-arm64 release container test clean

build:
	go build -o $(NAME) .

linux-amd64:
	mkdir -p dist/linux-amd64
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/linux-amd64/$(NAME) .

linux-arm64:
	mkdir -p dist/linux-arm64
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/linux-arm64/$(NAME) .

release:
	rm -rf dist/release && mkdir -p dist/release
	@for t in $(RELEASE_TARGETS); do \
		os=$${t%/*}; arch=$${t#*/}; \
		echo "building $${os}_$${arch}"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags="-s -w" -o dist/release/$(NAME)_$${os}_$${arch} . || exit 1; \
	done
	cd dist/release && shasum -a 256 $(NAME)_* > SHA256SUMS

container:
	podman build -t $(NAME):local -f Containerfile .

test:
	@test -z "$$(gofmt -l .)" || (echo "Run gofmt -w ." && gofmt -l . && exit 1)
	go vet ./...
	go test ./...

clean:
	rm -rf dist $(NAME)
