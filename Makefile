.PHONY: build web run dev test check clean

# Build the frontend, then the single Go binary that embeds it.
build: web
	go build -o bin/watchparty ./cmd/watchparty

web:
	cd web && npm ci && npm run build

# Run the built binary with settings from dev.env (copy .env.example to dev.env first).
run: build
	set -a && . ./dev.env && set +a && ./bin/watchparty

# Live development: Vite serves the app with hot reload, Go serves the API and
# proxies everything else to Vite. Open http://localhost:8080.
dev:
	cd web && npm run dev & \
	set -a && . ./dev.env && set +a && WP_DEV_PROXY=http://localhost:5173 go run ./cmd/watchparty

test:
	go vet ./...
	go test -race ./...
	cd web && npm test && npm run check

clean:
	rm -rf bin web/dist/assets
