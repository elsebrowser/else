# Contributing to Else

Bug reports, small test cases and pull requests are welcome. For a bug,
include the Else revision, operating system, steps to reproduce, what you
expected and what happened. A short HTML file is useful for rendering bugs.
Leave private recordings, HAR files and browsing data out of reports.

Ideally, open an issue or join an existing one before starting any change, even a small fix. This gives everyone a chance to discuss the approach. When you're ready, open a pull request against `main` from a branch in your fork and link to the issue. The [roadmap](ROADMAP.md) suggests areas to work on.

## Example pull request for a line-breaking bug

With the [build prerequisites](README.md#build-and-test) installed, run
these commands on macOS from the Else repository root. Skip the clone if
you already have the trusted WPT fork in `../wpt`.

```sh
git clone --depth 1 --branch else-fixes https://github.com/elsebrowser/wpt.git ../wpt
test/wpt/wpt.sh renders -full css/css-text/word-break/word-break-normal-th-000.html
```

This Web Platform Test (WPT) checks where Thai text wraps with
`word-break: normal`. The reference forces a line break before the final
`ไทย`. The browser should make the same break automatically.

On failure, compare the `.test.png` and `.ref.png` files under
`testdata/wpt/images/css/css-text/word-break/`. If the browser chooses
the wrong break, isolate the input in a Go test alongside the
[line-breaking code](internal/render/typography/linebreak/). Check that
the test fails, then fix the general rule and rerun the test.

Repeat the `renders` command and check the result table for a pass.
The `-full` flag prevents reuse of earlier passes. If the example already
passes on your branch, choose another failing case.

Before submitting, run `make ci` and follow the
[WPT regression checks](test/wpt/README.md#regression-checks) with
`DIRS=css/css-text/word-break`. The regression check allows existing
failures, so include the individual test's before and after results in
your pull request. Mention any [checks](test/README.md) you couldn't run.
