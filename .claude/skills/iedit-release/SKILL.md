---
name: iedit-release
description: Tag an IEDIT release and build its tarballs for Linux, macOS and FreeBSD; also squash work-in-progress commits. Use only when the maintainer asks ("tag", "build", "squash the WIP").
---

# Releasing IEDIT

Since 2.0 the history is kept: changes are ordinary commits, and a
release is an annotated tag on one of them (`iedit-2.0`, `iedit-2.1`
...).  Do only the steps asked for; the maintainer pushes.

## Squashing work in progress ("squash")

Only commits that are work in progress toward one change, and not yet
pushed, are squashed -- for example a change and the fixes to it:

    git reset --soft BASE        # BASE: the last commit to keep as is
    git commit                   # one message for the whole change

Check the tree is the same before and after (`git rev-parse HEAD^{tree}`).
Keep every `Co-Authored-By:` trailer of the commits folded together.
Never rewrite history that has been pushed.

## Tag ("tag")

1. Write the tag's message: the release's name ("IEDIT 2.1"), then what
   it adds and fixes since the last release, as a list (`git log
   LAST..HEAD` is the source).  Lines at most 72 columns; end with a
   `Co-Authored-By:` trailer for each assistant that contributed.
2. `git tag -a TAG -F message-file`; `git describe --tags` should print
   TAG.  Move an existing tag (`-f`) only if it has not been pushed, or
   the maintainer says so.

## Build ("build")

Pushing a release tag makes GitHub build and publish the tarballs
(`.github/workflows/release.yml`, described in DEVELOPERS.md under
"Releases").  Build them here only to check a release before tagging,
or when the maintainer asks:

    rm -f dist/*.tar.gz
    for t in linux/amd64 linux/arm64 linux/s390x darwin/arm64 \
             darwin/amd64 freebsd/amd64 freebsd/arm64; do
        make dist GOOS=${t%/*} GOARCH=${t#*/}
    done

Each tarball is `dist/iedit-VERSION-DATE-OS-ARCH.tar.gz` (DATE is the
commit's, YYYYMMDD).  Check every one:

- it unpacks to `iedit-VERSION/` and an `iedit` link to it;
- `iedit-VERSION/INSTALL` is there, and `share/doc/iedit/` has
  `LICENSE` and `THIRD-PARTY-NOTICES`;
- `file iedit-VERSION/bin/iedit` is Mach-O for darwin, ELF otherwise.

Run the linux-amd64 binary's `-version` (it needs a terminal:
`script -qc "path/bin/iedit -version" /dev/null`): it prints
`IEDIT TAG` -- with `+` and the commit's short hash for an alpha, beta
or rc version.

## Before a release

- `go vet ./...`, `go test -count=1 ./...`, `make`,
  `ALL=1 tools/runtests.sh`, and `go vet` for `GOOS=darwin` and
  `GOOS=freebsd` (with `CGO_ENABLED=0`) all clean.
- The working tree is clean (`git status`).
