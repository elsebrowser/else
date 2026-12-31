# Else Browser

Else Browser is written in Go with the else-browser CLI and a native macOS app, Else.app.

- Support only modern browser technologies - http1/2, TLS 1.3, https only, UTF-8 only.
- Use the simplest possible solution until we need something more complex
- Don't add restrictions or controls unless required
- Ask the user before creating backups of files or Git branches, including recovery bundles.
- Never search the entire disk. Only do targeted searches of specific areas.
- Keep fonts usable for layout, metrics, kerning, positioning, variation axes and outlines. Ignore font-defined glyph substitutions and ligatures, including OpenType GSUB and Apple morx, during measurement and painting. CSS, JavaScript, native and third-party shapers must respect this policy.
- Always use trusted fonts for browser UI and built-in pages, especially about:settings. Disable optional ligatures and contextual alternates on security-sensitive native text. With trusted fonts only enabled, ignore all author font faces, including local aliases, embedded data and script-created faces.
- Only dedicated WPT binaries built with WPT_FONTS=relaxed may use non-contextual font substitutions. Never apply GSUB contextual substitutions in any mode. Keep relaxed results separate from browser scores.
- Always work on a feature branch in a separate Git worktree. Never work directly on `main`.
- Always commit unsigned using `git commit --no-gpg-sign`.
- Use `git replay` for all rebases. Avoid `git rebase` because it can leave stale rebase directories in worktrees.
- Keep Git history linear. Immediately before merging, replay the feature branch onto the latest target branch. If the target moves, replay again. Use only `git merge --ff-only` and never create a merge commit. Individual commits may also be cherry-picked.

## Documentation

- Keep documentation changes focused. Routine code changes, refactors and test runs do not require edits to the docs. Update only the affected passages when a change makes published behaviour, build instructions, paths or architecture inaccurate, or when the user asks. Avoid unrelated rewrites, formatting changes, timestamps, commit IDs and running progress logs.
- Write Markdown prose with one line per paragraph. Let the editor wrap text. Preserve line breaks required by Markdown and code.
- Keep the root README short. Put detailed build instructions in `docs/llms/build.md`, native app instructions in `docs/llms/macos.md` and release checks in `docs/llms/release.md`. `mac/README.md` introduces the app. `test/README.md` covers suites, tools and site comparisons, `test/wpt/README.md` covers WPT and `testdata/README.md` describes local data.
- Public references cover [architecture](docs/architecture.md), [browser comparison](docs/browser-comparison.md) and [security](docs/security.md), with figures in `docs/images/`. Detailed [JavaScript](docs/llms/javascript.md) and [rendering](docs/llms/rendering.md) notes live in `docs/llms/`. The third-party notices under `docs/licenses/` are tracked build inputs.
- Keep private planning and engineering notes in the Git-ignored `docs/internal/`, proposals in `docs/internal/ideas/` and testing notes in `docs/internal/testing/`. Keep private notes out of Git and public links.

## Build outputs

- Put normal runnable builds and their required files in this checkout’s `bin/`. `make build` writes `bin/else-browser`. `make build-js` also writes `bin/else-js`. The signed app is `bin/Else.app`. Do not install into the global Go bin directory unless explicitly requested.
- Put **all test builds** and their required runtime files under `bin/test/`, including compiled Go tests, helper commands, workers, native probes and test app bundles. Group them by purpose. `make test-tools` builds the site commands in `bin/test/sites/` and WPT tools in `bin/test/wpt/`. Keep trusted fixture builds separate from production workers.
- Keep build intermediates and scratch work in Git-ignored `tmp/`. Create it if missing. Use it for one-off programs, temporary logs and short-lived checks. Clean up only the scratch files created for the task. Never rely on its contents surviving. Use the toolchains’ default caches. Keep scratch work out of `bin/` and `testdata/`.
- Local app activity and bug reports go in `log/`. Test results go in `testdata/`.

## Build and test

- Run Make from the repository root. `make ci` runs all Go tests, including JavaScript unit tests. `make ci-mac` adds the unsigned app build and production JavaScript integration checks. `make test-js` tests JavaScript integration separately.
- `make wpt` uses the local sample. `make wpt-check` runs the selected regression suite. `test/wpt/wpt.sh` supports targeted runs and `test/sites/sites.sh list` checks the offline inventory.

- When a failure is confirmed to be a WPT test, reference or fixture bug, fix it in the local WPT repository (`../wpt` relative to the main Else Browser checkout) on the `else-fixes` branch. Preserve the assertion, commit the correction there with `git commit --no-gpg-sign`, and rerun the affected test and suite. Report the WPT commit separately from engine changes. A saved patch alone is insufficient.
- Never send WPT results to a scratch folder. Always run `wptreftest` without `-out`, so results go in `testdata/wpt`. The runner only skips tests that passed before if it finds their results in its output folder, so any other folder makes it run every test. Check that its output says how many tests were not run again.
- Use local fixtures, saved recordings or HAR imports for all site tests, benchmarks and comparisons. Check `testdata/recordings/` and `testdata/imports/` in the main checkout, even when testing from another worktree.
- Only use a live URL on the first run of a new test page with no existing capture. Save that run for offline replay. Never fetch missing resources live during replay or repeat a live capture because a file is missing. Report any gaps.
- Never ask for access to Chrome. If a check requires Chrome, ask the user to perform it and share the result.
- Never launch headless Chrome from the shell or through comparison tools, including `sitecompare -har`. For HAR imports use the offline reader directly. Use the Else engine and saved screenshots for comparisons. If a matching Chrome reference is missing, report the gap and leave that comparison unscored.
- Use Go 1.27.5 or later and Make.
- Use `make compile-mac` to check macOS builds. It compiles the app, services and helpers without a signing identity and leaves the app bundle untouched.
- For a signed build, tell the user to run `make mac` in their own Terminal, or `make run` to build and launch. Both compile any changes automatically. Only run signing targets or override `MAC_IDENTITY` for ad hoc signing if explicitly requested.
- For a manual bug retest that needs diagnostics, tell the user to run `make run-log` in their own Terminal from the feature worktree. For script errors, enable “Trace browser API access in Console” in Settings and reload in a regular window. Check that worktree’s private `log/activity.log` and `log/responses/`. Tracing can affect script behaviour. Restore the previous tracing setting and rebuild with `make run` to turn off continuous logging.
- No CGO.
- Minimise external dependencies.

## Dependencies
- Use stdlib if possible
- Use golang.org/x if not (for html for example)
- Use other dependencies sparingly after discussion
- Prefer focused, tagged modules with few transitive dependencies. Avoid `github.com/tdewolff/font` for WOFF2 decoding. Its broad font toolkit, untagged version and extra dependencies are a poor fit for this single task.
- Before adding a decoder, compare Cgo-free binary size, speed, memory use and malformed-input handling. Consider how much code we would need to review and vendor.

## Project layout

- `cmd/else-browser/` is the CLI. `cmd/else-supervisor/` builds the tab supervisor (`else-engine`) and `cmd/else-engine/` builds the document renderer (`else-renderer`).
- `internal/browser/session/` owns history and cancellation. `internal/browser/navigation/` loads pages. `internal/network/client/` handles HTTPS and redirects. `internal/lib/{policy,weburl,content}/` handles request and response rules.
- `internal/dom/html/` builds pages using `internal/dom/document/`. `internal/css/` contains parsing, selectors and style calculation. `internal/render/` contains layout, painting, typography, controls and text output for the CLI and reader.
- `internal/supervisor/` manages tab and renderer communication. `internal/script/javascript/` contains the JavaScript engine and worker.
- `mac/app/` contains the Swift entry point, icon, property list and app entitlements. `mac/engine-service/` and `mac/worker-service/` contain the XPC services. `mac/media/` contains the decoder. Shared native code and helper entitlements live in `mac/shared/`, build helpers in `mac/scripts/` and native checks in `mac/test/`.
- Keep Go package tests beside their packages. Cross-package suites live in `test/sites/`, `test/javascript/`, `test/benchmarks/`, `test/stresstests/` and `test/wpt/`. Shared helpers live in `test/internal/fixture/` and `test/pixeldiff/`. Give every test command its own `test/cmd/<name>/` package. Never add temporary tests such as `zz_test.go` to `internal/`.

## Local test data

- Only `testdata/README.md` is tracked. Never commit test data or put code, tools or binaries under `testdata/`. Go skips that directory when building.
- Saved pages and samples go in `testdata/fixtures/`, generated pictures in `testdata/renders/`, reference screenshots in `testdata/compare/`, scores in `testdata/scores/` and WPT tables and baselines in `testdata/wpt/`. Tests that need unavailable local fixtures should skip.
- Preserve private comparison reports in `testdata/reports/`, raw HAR exports in `testdata/imports/` and offline recordings in `testdata/recordings/` during cleanup.
