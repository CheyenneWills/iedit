#  make                       build ./iedit (it runs where it is) and
#                             ./iedit-synconv, the grammar converter
#  make test                  the formatting, go vet, the unit tests, the
#                             screen tests
#  make fmt                   format the Go source (gofmt4: 4 spaces)
#  make fuzz                  run each fuzz test for FUZZTIME (30s): what
#                             fails is kept in testdata/fuzz
#  make install               install it: PREFIX (/usr/local), DESTDIR
#  make VERSION=v             the version QUERY VERSION shows (git
#                             describe, else unknown; an alpha, beta or
#                             rc's with +the commit's short hash)
#  make uninstall
#  make dist                  a tarball to unpack anywhere, in dist/:
#                             iedit-VERSION-DATE-OS-ARCH.tar.gz (DATE
#                             the commit's, YYYYMMDD), holding
#                             iedit-VERSION/ and a link iedit to it
#  make dist GOOS=linux GOARCH=s390x
#                             ... for another system (any Go knows:
#                             go tool dist list)
#  make dist-all              ... for each of DIST_TARGETS
#
#  Installed: the program and the converter in $(BINDIR); the grammars,
#  macros, language server configurations and the help in $(DATADIR);
#  the README, the license, the third-party notices and the sample profile
#  (examples/profile.sample) in $(DOCDIR); the REXX hosts that have been
#  built (make -C rexx) in $(LIBEXECDIR).  The program finds them from
#  where it is (../share/iedit and ../libexec/iedit), so the installed
#  tree can be moved; where they are when built (from PREFIX) is the last
#  place it looks.  $(SYSCONFDIR), /etc/iedit whatever the PREFIX, is
#  looked in just before them, for macros, grammars, language server
#  configurations and a profile put there for everyone (install does not
#  make it).

PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin
DATADIR ?= $(PREFIX)/share/iedit
DOCDIR ?= $(PREFIX)/share/doc/iedit
LIBEXECDIR ?= $(PREFIX)/libexec/iedit
SYSCONFDIR ?= /etc/iedit
INSTALL ?= install
GO ?= go
# the version: git describe of this tree when it is a git checkout, else
# unknown (make VERSION=1.2 for a release tarball)
VERSION ?= $(shell test -e .git && git describe --tags --always --dirty \
   2>/dev/null || echo unknown)
# what QUERY VERSION and -version show: the version, and while it is an
# alpha, beta or rc, the commit's short hash too (iedit-2.1-rc1+1a2b3c4)
# -- unless git describe already has it (-gHASH: commits after the tag)
GIT_SHA := $(shell test -e .git && git rev-parse --short HEAD 2>/dev/null)
PRERELEASE = $(or $(findstring alpha,$(VERSION)),$(findstring beta,$(VERSION)),$(findstring rc,$(VERSION)))
VERSION_SHOWN = $(VERSION)$(if $(and $(GIT_SHA),$(PRERELEASE)),$(if $(findstring -g,$(VERSION)),,+$(GIT_SHA)))

LDFLAGS = -X iedit/internal/config.dataDirX=$(DATADIR) -X iedit/internal/config.libexecDirX=$(LIBEXECDIR) \
   -X iedit/internal/config.SysConfDirX=$(SYSCONFDIR) -X iedit/internal/config.versionX=$(VERSION_SHOWN)

# the system a tarball is for: this one unless given
GOOS ?= $(shell $(GO) env GOOS)
GOARCH ?= $(shell $(GO) env GOARCH)
DIST_TARGETS ?= linux/amd64 linux/arm64 linux/ppc64le linux/s390x \
   darwin/amd64 darwin/arm64 freebsd/amd64 freebsd/arm64
# (a tag iedit-2.0 gives iedit-2.0, not iedit-iedit-2.0): the directory
# in the tarball, and the tarball's name with the date of the commit it
# is built from (the same each time it is built; not a git checkout:
# the day it is built) and the system it is for
DIST_DIR = iedit-$(patsubst iedit-%,%,$(VERSION))
ifndef DIST_DATE
DIST_DATE := $(shell test -e .git && git log -1 --format=%cd --date=format:%Y%m%d 2>/dev/null)
ifeq ($(DIST_DATE),)
DIST_DATE := $(shell date +%Y%m%d)
endif
endif
DIST_NAME = $(DIST_DIR)-$(DIST_DATE)-$(GOOS)-$(GOARCH)

all: iedit iedit-synconv

# (go build works out itself what needs building again)
iedit: FORCE
	$(GO) build -ldflags "$(LDFLAGS)" -o iedit ./cmd/iedit

# the grammar converter (Sublime Text's grammars to IEDIT's)
iedit-synconv: FORCE
	$(GO) build -o iedit-synconv ./cmd/iedit-synconv

test: iedit
	@$(GO) run ./tools/gofmt4 -l cmd internal tools || \
	   { echo "not formatted as gofmt4 does it: make fmt"; exit 1; }
	$(GO) vet ./...
	@# (it builds elsewhere too: what is Linux's alone is kept to Linux)
	@for t in $(VET_TARGETS); do \
	   CGO_ENABLED=0 GOOS=$${t%/*} GOARCH=$${t#*/} $(GO) vet ./... || \
	      { echo "go vet fails for $$t"; exit 1; }; \
	done
	$(GO) test ./...
	tools/runtests.sh

# the other systems make test checks the program builds for
VET_TARGETS ?= linux/arm64 linux/s390x darwin/arm64 darwin/amd64 freebsd/amd64 freebsd/arm64 openbsd/amd64 netbsd/amd64

# each fuzz test in turn (make test runs only their seeds)
FUZZTIME ?= 30s
fuzz:
	@for p in $$($(GO) list ./cmd/... ./internal/...); do \
	   for f in $$($(GO) test -list '^Fuzz' $$p | grep '^Fuzz'); do \
	      echo "== $$p $$f"; \
	      $(GO) test -run '^$$' -fuzz "^$$f\$$" -fuzztime=$(FUZZTIME) \
	         $$p || exit 1; \
	   done; \
	done

# Go source is formatted as gofmt does, but indented 4 spaces: gofmt4,
# not gofmt (which puts tabs back)
fmt:
	$(GO) run ./tools/gofmt4 -w cmd internal tools

install: iedit iedit-synconv install-data
	$(INSTALL) -d $(DESTDIR)$(BINDIR)
	$(INSTALL) -m 755 iedit iedit-synconv $(DESTDIR)$(BINDIR)
	@for h in rexx/iedit-rexx-oorexx rexx/iedit-rexx-regina; do \
	   if [ -f $$h ]; then \
	      echo $(INSTALL) -m 755 $$h $(DESTDIR)$(LIBEXECDIR); \
	      $(INSTALL) -d $(DESTDIR)$(LIBEXECDIR) && \
	      $(INSTALL) -m 755 $$h $(DESTDIR)$(LIBEXECDIR) || exit 1; \
	   fi; \
	done

# everything but the program and the REXX hosts
install-data:
	$(INSTALL) -d $(DESTDIR)$(DATADIR)/syntax \
	   $(DESTDIR)$(DATADIR)/macros $(DESTDIR)$(DATADIR)/lsp \
	   $(DESTDIR)$(DATADIR)/docs $(DESTDIR)$(DOCDIR)/examples
	$(INSTALL) -m 644 syntax/*.syn $(DESTDIR)$(DATADIR)/syntax
	$(INSTALL) -m 755 macros/*.iedit $(DESTDIR)$(DATADIR)/macros
	$(INSTALL) -m 644 macros/*.py $(DESTDIR)$(DATADIR)/macros
	$(INSTALL) -m 644 lsp/*.json $(DESTDIR)$(DATADIR)/lsp
	$(INSTALL) -m 644 docs/*.help docs/guide.md docs/grammar-reference.md \
	   $(DESTDIR)$(DATADIR)/docs
	$(INSTALL) -m 644 README.md INSTALL LICENSE THIRD-PARTY-NOTICES \
	   docs/grammar-reference.md $(DESTDIR)$(DOCDIR)
	$(INSTALL) -m 644 docs/profile.sample $(DESTDIR)$(DOCDIR)/examples

uninstall:
	rm -f $(DESTDIR)$(BINDIR)/iedit $(DESTDIR)$(BINDIR)/iedit-synconv
	rm -rf $(DESTDIR)$(DATADIR) $(DESTDIR)$(DOCDIR) $(DESTDIR)$(LIBEXECDIR)

# A tree for GOOS/GOARCH -- bin/iedit (static: no C library needed),
# share/iedit, share/doc/iedit, src/rexx -- in a tarball holding the tree
# as iedit-VERSION and a link iedit to it: cd /opt; tar -xzf the tarball
# gives /opt/iedit-VERSION and /opt/iedit (which a later version's
# tarball points at its own).  The program finds its files from where it
# is, so the tree can go anywhere.  The REXX host is a C program: build
# it on the system itself (make -C /opt/iedit/src/rexx install puts it
# in the tree's libexec/iedit).
dist:
	rm -rf dist/$(DIST_NAME)
	CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) $(GO) build -trimpath \
	   -ldflags "-s -w $(LDFLAGS)" -o dist/$(DIST_NAME)/$(DIST_DIR)/bin/iedit \
	   ./cmd/iedit
	CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) $(GO) build -trimpath \
	   -ldflags "-s -w" -o dist/$(DIST_NAME)/$(DIST_DIR)/bin/iedit-synconv \
	   ./cmd/iedit-synconv
	$(MAKE) --no-print-directory install-data PREFIX= \
	   DESTDIR=$(CURDIR)/dist/$(DIST_NAME)/$(DIST_DIR)
	$(INSTALL) -m 644 INSTALL dist/$(DIST_NAME)/$(DIST_DIR)
	$(INSTALL) -d dist/$(DIST_NAME)/$(DIST_DIR)/src/rexx
	$(INSTALL) -m 644 rexx/iedit-rexx.c rexx/Makefile rexx/README.md \
	   dist/$(DIST_NAME)/$(DIST_DIR)/src/rexx
	ln -s $(DIST_DIR) dist/$(DIST_NAME)/iedit
	cd dist/$(DIST_NAME) && tar -czf ../$(DIST_NAME).tar.gz $(DIST_DIR) iedit
	rm -rf dist/$(DIST_NAME)
	@echo dist/$(DIST_NAME).tar.gz

dist-all:
	@for t in $(DIST_TARGETS); do \
	   $(MAKE) --no-print-directory dist GOOS=$${t%/*} GOARCH=$${t#*/} \
	      VERSION=$(VERSION) DIST_DATE=$(DIST_DATE) || exit 1; \
	done

clean:
	rm -f iedit iedit-synconv
	rm -rf dist

.PHONY: all test fmt fuzz clean install install-data uninstall dist dist-all \
   FORCE
