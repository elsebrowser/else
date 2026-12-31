# CSS reference tests

Run `make wpt` offline. The fixtures and their references come from
[web-platform-tests/wpt at 450a3ea](https://github.com/web-platform-tests/wpt/tree/450a3ea0746368c1b96e427faa7aaeb7c9d30c65/css)
under the upstream license, kept beside them in `testdata/fixtures/wpt/`. Paths are relative to css/CSS2 except css-text, css-values, css-flexbox and css-sizing paths (relative to css)
and css-selectors (from css/selectors). The shared green-square reference
comes from css/reference. Its CSS CDATA delimiters were removed for HTML parsing.

The Go test renders both sides of each comparison at 800 × 600 CSS pixels
and 1× scale. It checks exact pixels for both match and mismatch links.
The new Selectors Level 4 fixtures use HTML5. The earlier XHTML files use HTML-compatible markup. The runner uses the
HTML parser and bundled fonts. This small sample measures rendering only,
without XML parsing, JavaScript or an official WPT browser harness.

| Feature | Pass | Expected failure | Skip |
|---|---:|---:|---:|
| Selectors | 6 | 0 | 0 |
| Cascade | 3 | 0 | 1 |
| Display | 1 | 0 | 0 |
| Font weight | 2 | 0 | 0 |
| Whitespace and character widths | 2 | 0 | 0 |
| Block width arithmetic | 1 | 0 | 0 |
| Selectors Level 4 — :has() | 7 | 0 | 0 |
| Flexbox growth | 3 | 0 | 0 |
| Block aspect ratios | 8 | 0 | 0 |
| Total | 33 | 0 | 1 |

`cascade-001` requires a user stylesheet and is skipped.

## Selector data checks

Separately, 53 literal selector and expected ID pairs from is-where-basic,
is-where-not and not-complex run through the Go CSS cascade. The runner
applies a non-inherited background to matching elements and compares their
IDs with the fixture. These checks do not execute JavaScript, test the DOM
querySelectorAll API or count towards the pixel comparison totals.

## JavaScript DOM and CSS checks

Run `make test-js` or `CGO_ENABLED=0 go -C internal/script/javascript test ./engine -run TestWPT -v`.
Ekuma runs 16 HTML fixtures and two window scripts. The 170
subtests run offline, independently of the Go cascade and pixel comparisons.

| Subject | Fixtures | Subtests |
| --- | ---: | ---: |
| :is(), :where() and :not() | 3 | 53 |
| CSS.escape() and scoped queries | 2 | 14 |
| Fragment queries after mutation and child counts | 3 | 3 |
| TreeWalker skip and reject filters | 3 | 8 |
| NodeIterator removal during filtering | 1 | 4 |
| Template cloning and nested serialization | 2 | 6 |
| Escaped ID selectors and invalid code points | 1 | 68 |
| Live list iteration, indexing and batched mutations | 3 | 14 |

The additional files under `css/cssom`, `dom` and `html`
preserve their paths from [WPT at 450a3ea](https://github.com/web-platform-tests/wpt/tree/450a3ea0746368c1b96e427faa7aaeb7c9d30c65)
and use the same upstream license. The local harness
checks completion counts, supplies named globals to the original three
selector fixtures and loads the traversal and HTML helpers from disk.
The two `.window.js` fixtures run against fresh, empty HTML documents.
Trailing blank lines were removed from NodeList-live-mutations.window.js
and AddEventListenerOptions-passive.any.js. Unknown external dependencies
fail the test. The suite uses a subset of the upstream harness API.

## Full reftest runs

`make wpt-reftests` runs reftests and testharness.js tests from a local
checkout of [Else’s WPT fork](https://github.com/elsebrowser/wpt/tree/else-fixes).
From the main Else checkout, clone it once if you do not already have it.

```sh
git clone --branch else-fixes https://github.com/elsebrowser/wpt.git ../wpt
make wpt-reftests DIRS="css/css-flexbox css/selectors"
make wpt-reftests DIRS=css/css-grid WPT_FLAGS=-images
```

The default run uses the browser’s font restrictions. To compare non-contextual glyph substitutions with earlier results, run `make wpt-reftests WPT_FONTS=relaxed DIRS=css/css-fonts`. This builds the runner and JavaScript worker with the same test-only setting. Results and baselines go under `testdata/wpt/relaxed-fonts/`. Use the same setting for both sides of a comparison and report these scores separately.

By default all linked worktrees use `../wpt` relative to the main checkout.
Set `WPT=/path/to/wpt` to use a different checkout.

`DIRS` defaults to all of `css`. The runner reads local files and never uses
the network. Failing tests do not make the command fail.

Results go to the Git-ignored `testdata/wpt/` directory, in a file named after
the Else and WPT commits. It has one sorted line per test, so `diff` shows
what changed between two runs. Uncommitted changes to tracked files add
`-dirty` to the name, and repeated runs overwrite that file. `-images` saves
the test and reference PNGs for each failure under `testdata/wpt/images/`.

After saving results in the default directory, the runner keeps the five newest tables and any older table that still holds the latest result for a test. It removes redundant tables and their timing files together. Regression baselines, saved checks and custom output directories are left alone.

- Pages are compared at 800 × 600 CSS pixels and 1× scale, with the
  differences allowed by the test's `fuzzy` annotation.
- Any `match` reference may pass. Every `mismatch` reference must differ.
  References of references are checked too.
- XHTML is parsed as XML, then laid out like HTML.
- Fixed elements are painted above the document, as in the macOS app.
- A test either passes or fails. One that the runner cannot run, such as one
  that loads a script missing from the checkout, counts as a failure and is
  listed below the table with the reason.
- Tests left out on purpose, such as pages that are not UTF-8, are in none of
  these numbers. `standing` and `leftOut` give the reason for each.

While working on one area, `test/wpt/wpt.sh new css/css-grid` rebuilds the
runner, runs only the tests that have not passed yet and lists those that now
do. Run it without arguments to see its other modes.

## CSS scoresheet

Run `make wpt-reftests FULL=1 DIRS=css WPT_FLAGS="-scoresheet testdata/wpt/css.html"` to generate a standalone page. Use a `.md` filename for Markdown. To score an existing result table offline, use the same runner and matching WPT checkout with `-score path/to/results.txt -scoresheet testdata/wpt/css.html`.

The [CSS report workflow](../../.github/workflows/css-report.yml) runs independently of CI. Pushes to `main` reuse cached passes for the pinned WPT revision and rerun the remaining CSS tests. The scoresheet shows how many passes were reused. A cache miss or manual run tests every page and refreshes the cache. Run the workflow manually on `main` to check for regressions in previously passing tests. It uses the pinned WPT checkout, the trusted fixture worker and the default font policy. Each run shows its scoresheet in the job summary. Only the current tip of `main` can update the [published scoresheet](https://github.com/elsebrowser/else/blob/wpt-scores/README.md). The publishing job needs permission to push to `wpt-scores` and creates that branch on the first run.

Pull requests show only the regression sample in their summary. A green check means every page in that column passed. The scored column follows the runner’s feature selection. The all-pages column includes every recorded skip and error.

## Regression checks

For the same check as a pull request, run on macOS with a clean reference
checkout of Else and a trusted local copy of the WPT fork. Both Else checkouts
need the WPT Make targets. From a linked feature worktree, compare with the
current contents of the main checkout using:

```sh
make wpt-check WPT_BASE="$(dirname "$(git rev-parse --path-format=absolute --git-common-dir)")"
```

This builds each version separately and runs both against the same WPT
checkout. GitHub uses the PR base SHA and the WPT commit pinned in
[ci.yml](../../.github/workflows/ci.yml). The default sample is CSS Nesting and
CSS Variables. Include shared fixtures in the workflow's sparse checkout when
extending the sample. These checks use the separate `jsfixture` worker for
trusted tests only. The production worker is exercised by `make ci-mac`.

To work in one checkout, capture a baseline **before** editing, then rerun
the check as often as needed. Both commands force a full run of the selected
directories, ignoring cached passes.

```sh
make wpt-baseline
make wpt-check
```

Use the same `DIRS` for both commands. Each baseline replaces the snapshot
in `testdata/wpt/baseline/<WPT commit>.txt` for that checkout. Keep WPT clean
between runs. To compare two existing result tables offline on any platform:

```sh
make wpt-compare BASELINE=path/to/before.txt CURRENT=path/to/after.txt
```

Compare matching suites and WPT revisions. A lost pass (including a skip),
a missing baseline test or any current `ERROR` fails the check. A new pass
cannot offset a lost pass. Existing failures and added tests are reported
without failing the check. Empty, duplicate and malformed input is rejected.
The exploratory `test/wpt/wpt.sh base` and `lost` commands use a separate list of
passes so they can inspect just part of a larger suite.

## JavaScript platform APIs

The additional platform fixtures are from [web-platform-tests at a5a31d7](https://github.com/web-platform-tests/wpt/tree/a5a31d7582af9a8c2f89b24921346de8ccf043bd)
under the upstream license, kept beside them in `testdata/fixtures/wpt/`. Run the same TestWPT command above.
The embedded harness runs each selected fixture in a fresh startup window.
The 2,013 platform checks and 170 earlier DOM and CSS checks total 2,183
across 92 fixtures. These selected cases include many variations of the
same operation. The counts do not measure overall browser compatibility.

The harness supports synchronous tests, queued `promise_test` cases and
`async_test` callbacks within the worker's startup limits. A fixture must
finish its expected number of subtests before the worker returns. Rejected
promises, callback errors and incomplete tests fail the run.

- UTF-8 encoding covers unpaired surrogates, default input and writing into
  bounded arrays without modifying the tail (18 subtests across 4 fixtures).
- Base64 covers HTML binary strings, invalid input and forgiving decoding with the local Base64 JSON vectors (380 checks including the setup promise).
- URL and URLSearchParams cover 124 subtests across 16 fixtures, including
  construction from FormData. These tests cover part of the WHATWG URL parser corpus.
- Structured clone runs 96 cases from the JavaScript-value, object graph,
  error and ArrayBuffer sections of the structured clone battery and its
  transferables companion. The local runner awaits every case. File, Blob,
  canvas, message port and shared memory cases are outside this selection.
- EventTarget and propagation cover 47 subtests across 19 fixtures, including
  listener ordering, moving targets, reentrant dispatch, passive listeners,
  abort signals and propagation stops.
- Headers cover 60 subtests across 5 fixtures for normalization, case,
  combination, live iteration and Set-Cookie handling. One Request fixture
  checks 6 forbidden method spellings. Worker tests separately exercise
  request cancellation, cloning and independent response body consumption.
- Blob reads cover 26 subtests across 3 fixtures. Response JSON construction
  and empty bodies add 30 across 2 fixtures. FormData construction, iteration
  and mutation add 40 across 9 fixtures.
- Web Storage covers 1,186 subtests across 13 fixtures. Of those, 1,106
  exercise `setItem` and property assignments with different strings.

### M8.3 controlled startup tests

The following Go tests use controlled fixtures outside the WPT counts.

- `TestStartupXHR` covers event order, headers, JSON, HTTP errors, HEAD,
  abort and network failure. `TestJavaScriptFetch` exercises the broker,
  a blocked cross-origin redirect, script insertion and a mapped module
  that re-exports a second mapped module.
- `TestWrittenScripts` checks nested writes, ordering, templates and blocked
  external scripts. `TestImportMap` covers scopes, exact and prefix matches,
  invalid addresses and package traversal.
- `TestSnapshotChanges`, `TestInvalidSnapshotRanges`, `TestWorkerReply` and
  `TestStartupAllowance` check large inputs, edits, malformed ranges, atomic
  fallback and the execution budget.

Run `CGO_ENABLED=0 go test ./internal/script/...` and `make test-js`. Where
macOS denies nested sandbox creation, use `make test-js-guard test-js-fixtures`
for the fallback check and trusted local integration tests.

### M8.4 startup reliability checks

These local tests and benchmarks are separate from the WPT counts.

- `TestLazyFontFaces` checks that waiting for font readiness does not enumerate
  stylesheets and that later reads return loaded faces. `BenchmarkFontsReady`
  measures startup with 2,000 unrelated CSS rules.
- `TestMediaQueryListeners`, `TestFragments` and `TestFormElements` exercise
  listener identity, template content and live form controls.
- `TestInlineErrorBeforeDeferredScript` checks recovery when a dependency runs
  later. `TestWorkerReply` verifies that a silent worker exit preserves both
  the original DOM and the process exit status.
