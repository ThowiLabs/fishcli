BINARY := fishcli
DIST := dist

.PHONY: build build-embedded test vet clean

# Build without a key: the binary needs FISH_AUDIO_API_KEY or --env-file.
build:
	mkdir -p $(DIST)
	CGO_ENABLED=0 go build -trimpath -o $(DIST)/$(BINARY) .

# Build with the key baked in. The key must arrive in FISHCLI_API_KEY
# or FISH_AUDIO_TOKEN from the builder's environment; it is never read
# from a file here and never committed. FISHCLI_MODEL and
# FISHCLI_VOICE are optional overrides for the built-in defaults.
API_KEY := $(or $(FISHCLI_API_KEY),$(FISH_AUDIO_TOKEN))
build-embedded:
	@if [ -z "$(API_KEY)" ]; then echo "FISHCLI_API_KEY or FISH_AUDIO_TOKEN is required" >&2; exit 1; fi
	mkdir -p $(DIST)
	CGO_ENABLED=0 go build -trimpath \
		-ldflags "-X main.embeddedAPIKey=$(API_KEY) -X main.defaultModel=$(or $(FISHCLI_MODEL),s2.1-pro-free) -X main.defaultReferenceID=$(FISHCLI_VOICE)" \
		-o $(DIST)/$(BINARY) .

test:
	go test ./...

vet:
	go vet ./...

clean:
	rm -rf $(DIST)
