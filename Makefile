.PHONY: web build test clean install

BINARY := flixofile
WEB_DIR := web
EMBED_DIST := internal/webui/dist

web:
	cd $(WEB_DIR) && NG_CLI_ANALYTICS=false npm run build
	find $(EMBED_DIST) -mindepth 1 ! -name '.gitkeep' -delete
	cp -R $(WEB_DIR)/dist/flixofile-web/browser/. $(EMBED_DIST)/

build: web
	CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/flixofile

test:
	go vet ./...
	go test -count=1 -race ./...
	cd $(WEB_DIR) && NG_CLI_ANALYTICS=false npx ng test --watch=false

install:
	@test -f $(BINARY) || (echo "Run 'make build' first as your normal user." && exit 1)
	install -d "$(DESTDIR)/usr/local/bin"
	install -m 0755 $(BINARY) "$(DESTDIR)/usr/local/bin/$(BINARY)"

clean:
	rm -f $(BINARY)
	find $(EMBED_DIST) -mindepth 1 ! -name '.gitkeep' -delete
