# Test data

This folder holds test artefacts only. Everything in it except this file is ignored by Git.

- **No code.** Go skips any folder named `testdata` when building, so a tool kept here would not build with the rest. Testing code goes in [test/](../test/README.md).
- **No scratch files.** Scratch runs, one-off builds and short-lived checks go in `tmp/` at the top of the checkout and are deleted when the task is done.
- **One folder per tool.** A tool writes only to the folder named after it, so its output can be cleaned on its own.
- **Private.** Recordings and HAR imports can contain personal data. Keep them local.

| Folder | What it holds | Safe to delete |
| --- | --- | --- |
| `recordings/` | Saved responses, latest suite pointer and Chrome screenshots for replaying sites offline | No |
| `imports/` | Original HAR exports. Restore a backed-up `HOST.har` here to regenerate a recording. | After backup and conversion to recordings |
| `fixtures/wpt/` | A small sample of web-platform-tests, with its licence, read by `make wpt` and the JavaScript engine's tests | Only if you can fetch it again |
| `fixtures/sites/` | Saved copies of seven developer sites, read by the page tests | Only if you can capture them again |
| `fixtures/hn-vote/`, `fixtures/flex-scroll-probe/` | Offline scrolling stress test and local reproduction | Keep |
| `renders/` | Saved PNGs, including one-off comparisons | Only pictures reproducible with `make renders` |
| `compare/` | Full-page Chrome reference pictures and comparison results | Keep for offline scoring |
| `scores/` | Scores from `test/sites/sites.sh score` and optional images | Yes, with recordings and references retained |
| `reports/` | Private reports, replay history and runner output | Preserve the entire directory |
| `regression/` | Manual bug triage notes | Archive if still useful |
| `wpt/` | Pass history, regression baselines, timing and diagnostic files | Keep result tables and baselines |
| `logs/`, `traces/`, `sticky/` | Optional test diagnostics | Yes, after investigation |

Old WPT logs, `*.times.txt` files and failure pictures in `wpt/images/`
can be discarded if their diagnostic history is no longer needed.
Removing result tables can cause previously passing cases to run again.

`make wpt-reftests` and `test/wpt/wpt.sh` share the result tables directly in
`wpt/`. Timing files end in `.times.txt`. In `wpt/baseline/`, the regression
checker keeps a snapshot per WPT commit and the exploratory helper keeps
`passed.txt`. `test/wpt/wpt.sh clean` removes only its logs.

What the app itself writes as it runs, such as bug reports, goes in `log/` at the top of the checkout.

Tests that need a folder from here skip when it is missing, so a fresh clone passes with fewer tests run.
