ROOT := $(CURDIR)
BACKEND := $(ROOT)/backend
FRONTEND := $(ROOT)/frontend

.PHONY: dev run build build-all test fmt verify frontend docker desktop-sidecar desktop-build

dev:
	@(cd $(BACKEND) && go run . --dev-cors --bind 127.0.0.1 --port 8080) & \
	BPID=$$!; \
	trap "kill $$BPID 2>/dev/null || true" EXIT INT TERM; \
	cd $(FRONTEND) && npm run dev

run: frontend
	cd $(BACKEND) && go run .

build: frontend
	cd $(BACKEND) && go build -trimpath -ldflags='-s -w' -o ../sefirot .

build-all: frontend
	mkdir -p dist
	cd $(BACKEND) && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o ../dist/sefirot-windows-amd64.exe .
	cd $(BACKEND) && CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -trimpath -ldflags='-s -w' -o ../dist/sefirot-windows-arm64.exe .
	cd $(BACKEND) && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o ../dist/sefirot-linux-amd64 .
	cd $(BACKEND) && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags='-s -w' -o ../dist/sefirot-linux-arm64 .
	cd $(BACKEND) && CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o ../dist/sefirot-macos-amd64 .
	cd $(BACKEND) && CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags='-s -w' -o ../dist/sefirot-macos-arm64 .

test:
	cd $(BACKEND) && go test -race ./...
	cd $(FRONTEND) && npm run typecheck && npm run lint

fmt:
	find $(BACKEND) -name '*.go' -print0 | xargs -0 gofmt -w

verify:
	test -z "$$(find $(BACKEND) -name '*.go' -print0 | xargs -0 gofmt -l)"
	cd $(BACKEND) && go vet ./... && go test -race ./...
	cd $(BACKEND) && ! go list -f '{{.ImportPath}} {{.Imports}}' ./internal/database ./internal/indexing ./internal/vaultfs ./internal/instance ./internal/semantic ./internal/bibliography ./internal/mathsearch | grep -E 'sefirot/internal/(server|sync)'
	cd $(FRONTEND) && npm run typecheck && npm run lint

frontend:
	node scripts/build-frontend.mjs

docker:
	docker compose build

desktop-sidecar:
	./scripts/build-desktop-sidecar.sh

desktop-build:
	./scripts/build-desktop.sh
