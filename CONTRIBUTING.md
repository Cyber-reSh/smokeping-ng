# Contributing to Smokeping-ng

Thank you for helping. Smokeping-ng is licensed under the GNU AGPL-3.0. By contributing you agree that your
contribution is licensed under the same terms.

## Developer Certificate of Origin

Every commit carries a `Signed-off-by` line (`git commit -s`). It states that you wrote the change or have the right
to submit it under the project license, as described in the [DCO](https://developercertificate.org/).

## Reporting bugs and ideas

Use the [issue forms](https://github.com/brightcolor/spng/issues/new/choose). Security problems go through a
private report instead, see [SECURITY.md](SECURITY.md).

## Building from source

You need Go (the version in `go.mod`) and Node.js. The web interface is built first, because the program embeds it:

```sh
npm --prefix web ci
npm --prefix web run build
go build -o spng ./cmd/spng
SPNG_DATA_DIR=./data ./spng serve
```

`scripts/e2e.sh ./spng` runs an end-to-end check of the built program.

## Workflow

1. Open an issue or comment on an existing one before large changes.
2. Branch from `main`, write the test first, then the code.
3. Run `go vet ./...`, `go test ./... -race` and, for changes in `web/`, `npm --prefix web test`.
4. `main` takes changes through pull requests with a green CI only.
   Open a pull request with exactly one label: `major`, `minor` or `patch` (default `patch`).
   Leave `VERSION` and tags alone; CI assigns them on merge. Write `@@VERSION@@` wherever a version number appears in text.

## Versions and tags

On merge, CI computes the next version from the label, writes it into `VERSION`, replaces `@@VERSION@@` in
`README.md` and `docs/`, commits with `[skip ci]` and sets the annotated tag `vX.Y.Z`. The tag starts the build of the release files,
the container image and the OPNsense package source.

## Conventions

- Everything in the repository is in English: identifiers, comments, commit messages, documentation, interface texts and error messages.
- Error messages tell the user what happened, the likely cause and the next step. Technical details such as codes may follow as an addition.
- Anything that shapes behavior (thresholds, intervals, limits, paths, lists) is a setting with a default, bounds and a help text,
  never a constant buried in code. Tests cover values other than the default.
- Dependencies must be compatible with the AGPL-3.0 (Apache-2.0, MIT, BSD, ISC, Zlib, MPL-2.0). CI checks this.
- No credentials, internal addresses or real measurement data in the repository.
