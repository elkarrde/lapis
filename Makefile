.PHONY: build test dist clean

VERSION := $(shell sed -n 's/^const version = "\(.*\)"$$/\1/p' cmd/lapis/main.go)
DISTDIR := dist
PLATFORMS := linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 windows-amd64

# One file that needs nothing else: no C library, and only the vendored code. -trimpath
# keeps this machine's paths, and so the user's name, out of the binary.
GOBUILD := CGO_ENABLED=0 GOPROXY=off go build -trimpath

build:
	$(GOBUILD) -o lapis ./cmd/lapis

test:
	GOPROXY=off go vet ./...
	GOPROXY=off go test ./...

# One archive per platform with the binary, LICENSE and README.md, and their checksums.
# Archives of other versions in $(DISTDIR) stay.
dist: test $(PLATFORMS:%=dist-%)
	cd $(DISTDIR) && sha256sum $(foreach p,$(PLATFORMS),$(call archive,$(p))) > lapis-$(VERSION)-SHA256SUMS
	@cat $(DISTDIR)/lapis-$(VERSION)-SHA256SUMS

archive = lapis-$(VERSION)-$(1)$(if $(filter windows-%,$(1)),.zip,.tar.gz)

dist-%:
	rm -rf $(DISTDIR)/lapis-$(VERSION)-$* $(DISTDIR)/$(call archive,$*)
	mkdir -p $(DISTDIR)/lapis-$(VERSION)-$*
	GOOS=$(word 1,$(subst -, ,$*)) GOARCH=$(word 2,$(subst -, ,$*)) $(GOBUILD) \
		-o $(DISTDIR)/lapis-$(VERSION)-$*/lapis$(if $(filter windows-%,$*),.exe) ./cmd/lapis
	cp LICENSE README.md $(DISTDIR)/lapis-$(VERSION)-$*/
	cd $(DISTDIR) && $(if $(filter windows-%,$*),zip -qrX $(call archive,$*),tar --owner=0 --group=0 --numeric-owner -czf $(call archive,$*)) lapis-$(VERSION)-$*
	rm -rf $(DISTDIR)/lapis-$(VERSION)-$*

clean:
	rm -f lapis lapis.exe
