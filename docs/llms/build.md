# Build and test

Use Go 1.27.5 or later and Make. Both targets disable Cgo. `make build` writes `bin/else-browser`. The examples below add this checkout’s `bin/` directory to the shell path for the current session.

```sh
make build
export PATH="$PWD/bin:$PATH"
else-browser example.com
make test
```

Use `else-browser -v hostname` or `else-browser --verbose hostname` to print the HTTP version, status, TLS version and cipher for each response to stderr. The final media type, decoded body size and fetch time appear there too. Page text stays on stdout.

Use `else-browser -version` to print the version. The CLI, the user agent and the app all take it from `internal/lib/version/VERSION`.

Run `else-browser -i [hostname]` to browse in memory. Type `open example.com`, a link number, `back`, `forward`, `reload`, `help` or `quit`. EOF also exits. Prompts and addresses go to stderr. The CLI keeps no cookies or saved history. Interactive text wraps at 80 columns. Use `-columns 100` to choose another width or enable wrapping for a single page. Simple tables align when they fit. Preformatted blocks keep their spacing. Add `-style` for bold ANSI titles and headings. Plain one-shot output stays unstyled and unwrapped by default.

Fetch tests use local Go test servers. No public site is required.

## Continuous integration

See the [test guide](../../test/README.md) for individual suites, helper commands and build outputs.

Use `make ci` for `go vet ./...` and the Go tests, including JavaScript unit tests. GitHub Actions also runs `make check-advisories` separately on each platform. On macOS, `make ci-mac` also builds the app without signing it and runs the production JavaScript integration tests. These are the same targets used by [GitHub Actions](../../.github/workflows/ci.yml). For the [WPT regression check](../../test/wpt/README.md#regression-checks), use `make wpt-check WPT_BASE=/path/to/reference-checkout` on macOS.

With Docker and BuildKit running, use `make build-linux` to write the Linux CLI and licenses to `bin/linux/`, or `make ci-linux` to run the Go tests in Ubuntu 26.04. Both targets use the Go version from `go.mod` and Docker’s default architecture. To match the x86-64 GitHub runner on Apple Silicon, use `DOCKER_DEFAULT_PLATFORM=linux/amd64 make ci-linux`. Emulation is slower. Docker caches modules and compilation between runs. Each CI run executes the tests again.

For the native app, see [macOS builds and signing](macos.md#native-macos-app). The [release checks](release.md) cover fuzzing, benchmarks and profiling.
