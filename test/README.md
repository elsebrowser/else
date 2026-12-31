# Tests

See [site comparisons](#compare-else-with-chrome) for recording, replay and screenshot comparisons with Chrome.

Run the commands below from the repository root. Go unit tests live beside
the packages they test. This directory contains the integration suites,
benchmarks and helper commands.

## Local CI

| Command | Coverage |
| --- | --- |
| `make ci` | `go vet ./...` and the Go suite, including JavaScript engine and worker unit tests (Ubuntu and macOS) |
| `make test-race` | Optional race detector run for 13 packages. Enables Cgo for the test command and writes binaries to `bin/test/race/` |
| `make check-advisories` | Installs a pinned `govulncheck` in `bin/test/advisories/` and checks imported packages against the public Go vulnerability database. Requires network access |
| `make ci-mac` | All of `ci`, the unsigned macOS build and production JavaScript integration tests |
| `make wpt-check WPT_BASE=/path/to/reference-checkout` | [Compare two builds](wpt/README.md#regression-checks) against the same local WPT files on macOS |

The [workflow](../.github/workflows/ci.yml) runs the platform checks and `make check-advisories` on Ubuntu and macOS for pull requests, pushes to main and manual dispatch. The WPT job compares the proposed merge with the pull request base. Each checkout keeps its own results.
No signing credentials, private recordings or live site tests are needed.
Tests requiring missing local fixtures skip on a clean checkout.

If the host denies nested sandbox creation, use `make ci compile-mac test-js-guard test-js-fixtures`
on macOS to verify the fallback and trusted fixtures. Only the production
integration run verifies a working sandboxed JavaScript launch.

## Local bug reports

On macOS, run the report data checks without signing or opening a window.

```sh
make compile-mac SMOKE=1
tmp/Else.app.build/supervised-smoke/Else --report-data-check
```

The checks use temporary files for standard and detailed reports, preview
attachments, developer logging and private browsing. The signed smoke suite
also exercises the report controls and captures a test view.

## Offline JavaScript scroll and reload comparison

Run [scroll.sh](benchmarks/scroll.sh) from the checkout root with a trusted local HAR and the exact HTTPS document URL from the capture. The script uses the offline HAR reader, the Go supervisor, the renderer and a JavaScript fixture worker. Fixture builds run scripts without the production sandbox. The benchmark never starts Chrome or fills gaps from the live site.

```sh
har=testdata/imports/news.ycombinator.com.article.har
url='https://news.ycombinator.com/item?id=51120999'
test/benchmarks/scroll.sh "$har" "$url"
POINTER=1 test/benchmarks/scroll.sh "$har" "$url"
PROFILE=1 POINTER=1 test/benchmarks/scroll.sh "$har" "$url"
SHARED=1 test/benchmarks/scroll.sh "$har" "$url"
```

In a worktree, point `har` at the capture in the main checkout. Use a long page that can scroll at least 1,900 px at 1050 × 519 CSS pixels, 125% zoom and 1× scale. The runner loads the page and reloads it twice. Each navigation reports elapsed time through the layout reply, stage timings, the cache result and hashes of geometry, controls and sampled tile rows. Compare matching runs on each branch using the same HAR and settings.

Use `SHARED=1` with a cacheable capture such as this HN article to repeat the run in a second tab of the same supervisor. The check requires a shared layout hit on the second tab’s first navigation, fresh JavaScript workers and identical initial geometry, controls and sampled tile pixels.

The first three frames settle at the top. Compare `top=1700` for the first scroll, then `1800`, `1900` and the return to `0`. Frame timings measure the round trip through the Go engine, excluding tile painting and AppKit display. `POINTER=1` places a pointer at viewport position (310, 120) from the first scroll onward.

`PROFILE=1` collects a CPU profile of each JavaScript worker’s first nonzero scroll, including snapshot preparation. Run `go tool pprof -top -cum DIR/*.pprof` with the printed directory under `testdata/reports/`. Use runs without profiling for timing comparisons.

## Test tools

On macOS, `make test-tools` builds all eight commands without starting a
test run. The site tools go in `bin/test/sites/`. The WPT runner and its
JavaScript worker go in `bin/test/wpt/`.

### [elserecord](cmd/elserecord/)

Records the responses Else receives when loading a page, without starting
Chrome. It saves response archives and a `results.json` manifest for offline
replay and scoring. `make elserecord` also builds the media helper.

### [sitecompare](cmd/sitecompare/)

Compares Else’s rendering of a page with Chrome reference images. It can
replay a recording, report differences at each viewport size and save images
for inspection. `make sitecompare` produces `sitecompare-tool`.

### [compare-runner](cmd/compare-runner/)

Attempts a replay of the latest saved HAR comparison at startup, then watches
`testdata/reports/runner/` for HAR or suite replay requests. It logs each
attempt and saves reports for completed comparisons.
`make compare-runner` starts a session with its own signed app and tools in a temporary directory under `bin/test/`.

### [inspect](cmd/inspect/)

Replays a response archive at a specified viewport size and looks for
elements whose text or class contains the query. It prints layout boxes and
styles for those elements and their ancestors. Build with `make inspect`.

### [jsreplay](cmd/jsreplay/)

Build with `make jsreplay`, then run `bin/test/sites/jsreplay URL WIDTHxHEIGHT ARCHIVE.zip ...` to check JavaScript startup offline in a fresh Else CLI session for each recording. The command reports timing and warnings by input number and exits unsuccessfully for a failed load, worker fallback, timeout or incomplete snapshot. It does not exercise interactive frames in the native app.

### [pagediff](cmd/pagediff/)

Compares saved Else images from a scoring run with Chrome’s full-page
screenshots. It lists the regions with the largest differences or writes a
side-by-side PNG of a selected region. Build with `make pagediff`.

### [reduce](cmd/reduce/)

Reads HTML from standard input and lays it out at the specified width in
pixels. It prints the box of each element with an `id`, which makes it useful
for checking small layout examples.

```sh
make reduce
printf '%s\n' '<!doctype html><div id="sample" style="width:160px;height:40px"></div>' | bin/test/sites/reduce 390
```

### [wptreftest](cmd/wptreftest/)

Runs reference tests and `testharness.js` tests from a local Web Platform
Tests checkout. It can reuse earlier passes or compare two result tables
for regressions. `make build-wpt` builds the runner and its script worker.

## Suites and supporting code

| Directory | Purpose |
| --- | --- |
| [benchmarks/](benchmarks/) | Rendering and native scrolling benchmarks |
| [javascript/](javascript/) | Script execution, origin checks and network behaviour |
| [sites/](sites/) | Layout checks for saved pages and optional PNG output with `make renders` |
| [stresstests/](stresstests/) | Offline scrolling under the renderer’s memory limits |
| [wpt/](wpt/README.md) | Local WPT sample, runner instructions and regression checks |
| [internal/fixture/](internal/fixture/) | Shared helpers for finding fixtures and saving renders |
| [pixeldiff/](pixeldiff/) | Image comparison and reference screenshot handling |

### Saved sites

[sites/sites.txt](sites/sites.txt) lists sites outside the main comparison
suite. [sites/sites.sh](sites/sites.sh) provides three workflows.

- `test/sites/sites.sh list` reports missing recordings and reference images without fetching pages.
- `test/sites/sites.sh score [NAME ...]` scores selected sites, or all saved sites and the main suite when no names are supplied. Results go in `testdata/scores/`. Set `SAVE=1` to retain images for `pagediff`.
- `make sites` builds the tools, records missing pages and generates missing Chrome references. This can access live sites and start Chrome. Sites marked `har` require an export in `testdata/imports/HOST.har`.

### Web Platform Tests

`make wpt` runs the small offline fixture set. For a separate WPT checkout,
[wpt/wpt.sh](wpt/wpt.sh) runs tests without earlier passes, reports failing
subtests, saves failure images and checks for lost passes. The [regression
check](wpt/README.md#regression-checks) reruns the complete selected set.

### Scrolling stress test

```sh
CGO_ENABLED=0 go test ./test/stresstests -run '^TestHNScroll$' -count=8 -v
```

Each run scrolls down and back up Hacker News item 51080177 in a fresh
process with the renderer’s Go memory budget and, on macOS, its address
space limit. The test skips if either `item.html` or `hn.css` is missing
from `testdata/fixtures/hn-vote/`. It never fetches the page.

## Build outputs and test data

Make puts test executables and their required files under `bin/test/`.
The site tools share `sites/` with their media and script helpers. The WPT
runner and worker use `wpt/` or `wpt-fixture/`. JavaScript tests use
`js-test/`, `js-fixtures/` and `js-worker/`. Native helpers use `mac/` and
test app bundles use `sandbox/` and `supervised/`. The comparison runner
keeps its own app and tools in a temporary `compare.*` directory here.

Once the tests have stopped, `bin/test/` can be removed and rebuilt.
The regular app stays in `bin/Else.app`, build intermediates in `tmp/`,
and results in `testdata/`.

Saved pages, recordings, reference images and test results stay in
[testdata/](../testdata/README.md). Git ignores these files. Recordings
and HAR exports can contain private data.

## Compare Else with Chrome

Keep raw HAR exports in `testdata/imports/` and replayable captures in `testdata/recordings/`. Comparison runs that use saved captures write to `testdata/reports/`. All three directories are private and ignored by Git. Offline replay uses the recordings and works without the original HAR files.

Run `make compare-live` in Terminal on the logged-in Mac to build Else and compare all 20 tracked pages at mobile and desktop sizes. It updates `testdata/recordings/COMPARISONS.md` and keeps dated screenshots and reports. The target checks the sandbox session and requires all native image probes to pass before publishing scores. Individual site failures remain unscored.

### Record once and replay offline

`make compare-live` records each successful Else viewport as a private `*-responses.zip` beside its screenshots. The archive includes the HTML, redirects, response metadata and bytes Else consumed for CSS, fonts, images, frames and video previews. Each browser still visits each viewport during this initial run. Older screenshot-only runs cannot be replayed.

After changing Else, run `make compare-replay` in Terminal. It rebuilds the app and renders the most recent recorded suite against the original Chrome PNGs, without contacting the sites. Results go to `testdata/reports/replay/COMPARISONS.md` and a dated report. Live scores stay separate. The latest suite is identified by `testdata/recordings/latest-recording.txt`. Even if a site fails, the successful pairs remain available for replay.

Else has no quirks mode, so comparisons add `<!DOCTYPE html>` to any page without a doctype, for both browsers. If an older recording lacks one, replay runs Chrome offline on that page instead of using its saved PNG. Recorded pages that name no encoding are read as UTF-8 and handled the same way.

For a quick check of layout work, `sitecompare-tool -score RESULTS.json RECORDINGS-DIR [PAGE-NUMBER ...]` lays out recorded pages and scores them against saved Chrome output, without starting Chrome or the app. Set `BOXES` to a directory written by `-boxes` to score the position of every element too. Set `FULL` to a directory written by `-full` to score every screen of a page instead of the first, which is blank on some pages without JavaScript. Both flags take `RESULTS.json RECORDINGS-DIR OUT-DIR [PAGE-NUMBER ...]` and run Chrome offline. `make score` does this for the usual recording with every screen, and builds the helper that AVIF pictures and video need. Use `make score PAGES="3 4"` for some of the pages, and `SCORE_RESULTS`, `SCORE_RECORDING` and `SCORE_SCREENS` for others.

In a development session where the signed app cannot start, use `make compare-replay-test` to run the same recording through the native test app. Its codec availability can differ. These reports stay in `testdata/reports/trials/replay/`. Prefer the same renderer for recording and replay because the portable renderer can request additional offscreen images.

Run `make compare-typography` to inspect Rust, Hacker News and W3C, or `make compare-typography TYPE_SITES=https://www.rust-lang.org/` for Rust. Use `make compare-typography-test` with the native test app. These targets add `-typography` to `sitecompare-tool -replay latest`. Chrome runs offline against the recorded responses with page scripts disabled. Set `CHROME` to override its executable. Open the dated `TYPOGRAPHY.md` for word metrics, enlarged crops and JSON. The signed app writes reports under `testdata/reports/typography/` and the test app under `testdata/reports/trials/typography/`. Keep each HTML file beside its PNGs. The report flags drift from the saved Chrome screenshots and leaves the official scores unchanged.

To focus on one site or use an older recording, supply the original URL or the directory containing its `results.json`. For example,

```sh
bin/test/sites/sitecompare-tool -replay latest https://www.cloudflare.com/
bin/test/sites/sitecompare-tool -record https://example.com/
bin/test/sites/sitecompare-tool -replay testdata/recordings/RUN_DIRECTORY
```

Replay uses the recorded viewport, scale and blocking settings. It applies the current browser’s resource policies and decoders. A newly requested resource absent from the archive makes that viewport incomplete. Refresh the recording to include new assets. Keep archives local as recorded documents and redirects can contain sensitive data.

### Experimental JavaScript comparisons

Native site comparisons disable scripting to match the static Chrome baseline. For a separate offline check, run `make compare-js JS_RECORDING=path/to/recording` on macOS. This builds the standalone renderer, JavaScript worker and image helper, checks the native formats and starts fresh Chrome profiles using archived responses. The standalone renderer lacks native app controls. Results go under `testdata/reports/javascript/`. A worker fallback is unscored. Missing scripts are flagged and may affect similarity even when both captures succeed.

After `make sitecompare-js`, use `bin/test/sites/sitecompare-tool -js -har DIR URL` to include saved script responses in a HAR import. For new public pages, `bin/test/sites/sitecompare-tool -js -record URL` lets Else fetch the page and its resources once per viewport, then runs Chrome offline. Only scripts actually fetched are saved. Use `-js -replay DIR` to rerun both engines offline. Keep these archives private and separate from the default suite.

### Compare from Chrome HAR files

Save a sanitized Chrome HAR with response content in the gitignored `testdata/imports/` directory as `HOST.har`. Use the exact HTTPS URL of the final document. For example, with `stackoverflow.com.har` and `www.microsoft.com.har`:

```sh
make mac sitecompare
bin/test/sites/sitecompare-tool -har testdata/imports https://stackoverflow.com/questions https://www.microsoft.com/en-us/
```

You can also pass a single HAR file. Both browsers render the saved HTML with JavaScript off. Captured stylesheets, images, fonts and complete MP4, MOV and WebM responses are available. Else applies its normal preview limits. Missing assets stay offline and can affect scores. A white Chrome viewport is left unscored. Keep exports and reports private as URLs and response bodies can contain personal data.

Find the table in `testdata/recordings/har/COMPARISONS.md`. To rerun Else against the same Chrome screenshots, use `bin/test/sites/sitecompare-tool -replay testdata/recordings/har/RUN_DIRECTORY`.

For pages hidden until JavaScript initialises a component, offline replay can use a reviewed Chrome PNG alongside the blank original. In the recording directory, `scripted-references.json` maps each original Chrome PNG filename to a Chrome capture object with `File`, `HTML` (document digest), `FinalURL`, `Version` and `Height`. Use the same recorded document and viewport. Only entries marked `Blank Chrome viewport` with an actually white original can use this fallback. The reports label these comparisons **Chrome JS enabled**. They include the effects of scripting differences. Replay reads only the saved image and metadata. Typography inspection still requires a script-free DOM.

### Local native comparison runner

Start `make compare-runner` from the checkout in a logged-in macOS Terminal. It builds a private copy of the signed app and tools for this session, then automatically replays the latest imported HAR comparison. Keep the Terminal open. Press Ctrl-C to stop. Restart to pick up browser changes.

While it is active, request an offline run from the checkout with either command. The suite needs an existing recording from `make compare-live`.

```sh
touch testdata/reports/runner/har.request
touch testdata/reports/runner/suite.request
```

The runner consumes only these two filenames and ignores their contents. It discards stale requests on startup and runs one job at a time. Repeated pending requests for the same job coalesce. No listener or background service is installed. Each replay requires passing native image probes.

Check `testdata/reports/runner/har.status` and `har.log` for the latest attempt. A successful replay writes `testdata/reports/runner/har/COMPARISONS.md` and a dated report. Substitute `suite` for `har` for the tracked recording. A failed attempt may leave a previous report in place.

### Individual comparisons

On macOS the tool defaults to the adjacent `Else.app`. Each viewport launches a fresh app process without opening windows or restoring cookies. It uses the tab engine, staged resources, video preview pass and visible tiles, including fixed overlays. AppKit draws native form controls into the corresponding document or fixed tiles before export. The report and JSON include the tab’s media diagnostics. Use `-app /path/to/Else.app` to select a build. Use `-app off` explicitly for portable rendering (the default outside macOS), preferably with a separate `-out` directory. Native launch failures never trigger a fallback.

For individual runs build with `make mac sitecompare` on macOS or `make sitecompare` elsewhere. The tool uses a fresh headless Chrome profile for each viewport. Set `CHROME` or pass `-chrome` with the executable path if Chrome is outside its usual macOS location or PATH. Chrome Headless Shell can also be specified.

```sh
make sitecompare
bin/test/sites/sitecompare-tool https://example.com/ https://go.dev/
bin/test/sites/sitecompare-tool -sizes 800x600 https://www.w3.org/
bin/test/sites/sitecompare-tool -suite
bin/test/sites/sitecompare-tool -scale 2 -reference chrome.png https://example.com/
```

By default the comparison tool disables Else’s domain and cosmetic filters so both engines can reserve the same space for adverts. This may load ad and tracking resources. Use `-block-ads` to compare the usual filtered Else view with unfiltered Chrome. Both the report and JSON record the setting. The browser and CLI defaults are unchanged.

Open `summary.html` in the run directory for the percentage of pixels that look the same at each size. Select a score or open the printed `index.html` path to view side-by-side PNGs, drag the overlay divider or highlight differences. Each run gets a new directory under `testdata/reports/live/` (override with `-out`). The report and `results.json` update after each comparison. A failed capture leaves the other browser’s result intact and the command exits nonzero after the run. Live runs refresh `COMPARISONS.md` in the archive directory. The table shows each URL’s latest unfiltered 1× result at the two default viewport sizes, ranked by mean similarity with incomplete pairs last. Screenshot and history links use absolute local paths for Markdown previews. Use `bin/test/sites/sitecompare-tool -rebuild-index` after moving the archive or to refresh it without fetching pages. To flag an invalid comparison, add `unscored.json` in that run’s directory mapping its full URL to a short reason such as `"Automation warning"`, then rebuild the index.

Reports contain URLs and page content. Keep private captures local.

Use `-suite` for regular runs. The tool flags a site for visual review when both default viewports differ by at most 1% of pixels, the document heights agree within 1%, the HTML and final URLs match, and Else reports no request failures. After checking the content and layout, put the exact URL on its own line in `testdata/reports/live/matched.txt` (or under `-out`). Regular runs skip those sites. Use `-all` to recheck the entire suite or pass a URL explicitly. Removing a URL from the file restores it to regular runs.

The starter suite covers BBC News, The Guardian, Wikipedia, GitHub, GOV.UK, Apple Mac, NASA, W3C, Books to Scrape, the Hacker News homepage and a Hacker News article. Use HTTPS URLs or loopback HTTP fixtures. The defaults are 390×844 and 1280×900 CSS pixels at 1× with JavaScript disabled in both engines. These are top-of-page viewports with desktop browser behaviour. URL fragments are ignored for capture. Else paints the Go layout with its fixed foreground, without native AppKit controls. Chrome captures after the load event and waits for document fonts to settle before measuring and taking the screenshot. For a saved PNG, supply one URL and a viewport capture without browser chrome. Set `-scale` to the capture’s pixel density (1–4). A 780×1226 PNG at 2× sets a 390×613 CSS viewport.

Both browsers load the URL independently. Review document hash and redirect warnings first. Even matching HTML can load different assets. The difference view highlights pixels whose colour differs noticeably from Chrome's, including font rasterisation and layout shifts. Use it to spot issues for review. Pixel differences alone do not fail the run.

The normal tests run offline. To include a local browser integration check, run `SITECOMPARE_TEST_CHROME="$CHROME" CGO_ENABLED=0 go test ./test/cmd/sitecompare -count=1 -v` with `CHROME` set to an executable. Use `SITECOMPARE_DEBUG=1` to see Chrome diagnostics.
