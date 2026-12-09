.PHONY: web build deb test clean install

BINARY := flixofile
VERSION ?= 0.1.0
WEB_DIR := web
EMBED_DIST := internal/webui/dist
LDFLAGS := -s -w -X github.com/Harsh9871/Flixofile/internal/config.Version=$(VERSION)

web:
	cd $(WEB_DIR) && NG_CLI_ANALYTICS=false npm run build
	find $(EMBED_DIST) -mindepth 1 ! -name '.gitkeep' -delete
	cp -R $(WEB_DIR)/dist/flixofile-web/browser/. $(EMBED_DIST)/

build: web
	CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/flixofile

deb: web
	chmod +x packaging/deb/build-deb.sh
	packaging/deb/build-deb.sh "$(VERSION)" amd64 dist
	packaging/deb/build-deb.sh "$(VERSION)" arm64 dist

test:
	go vet ./...
	go test -count=1 -race ./...
	cd $(WEB_DIR) && NG_CLI_ANALYTICS=false npx ng test --watch=false

install:
	@test -f $(BINARY) || (echo "Run 'make build' first as your normal user." && exit 1)
	install -d "$(DESTDIR)/usr/local/bin"
	install -m 0755 $(BINARY) "$(DESTDIR)/usr/local/bin/$(BINARY)"

clean:
	rm -rf $(BINARY) dist
	find $(EMBED_DIST) -mindepth 1 ! -name '.gitkeep' -delete
