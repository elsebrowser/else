# CSS Web Platform Tests

Else passed **32,392 of 36,765 recorded pages (88.1%)**. The remaining pages had 4,239 failures, 133 skips and one error. Each page or query variant counts once, regardless of how many assertions it contains.

The local runner scored **25,291 of 25,439 pages as passing (99.4%)**. Of the 148 failures in that score, 144 were in CSS View Transitions and four were in CSS Text.

## Reading the scores

The first two columns of numbers include every page in the saved CSS results. The last three use the [runner’s scoring rules](../test/cmd/wptreftest/report.go). The runner counts tests for features shared across mainstream browsers, including errors and unexpected skips as failures. For features with limited support it counts only passes. It excluded 2,551 limited or explicitly unsupported cases, 8,723 untagged pages and 52 quirks-mode pages. A dash means the runner scored no pages in that folder.

These results come from an incremental run against [Else’s WPT fork](https://github.com/elsebrowser/wpt/tree/3068d9673cea0c434273e7b0ba971c3e7d27c3b2/css). The runner reused 32,386 previous passes and ran 4,379 pages. Reuse can hide regressions. The test build used the default font policy and raised some resource limits, including the grid track limit. These figures measure the local suite and cannot predict how many sites will load.

See the [WPT guide](../test/wpt/README.md#full-reftest-runs) for instructions. To rerun every discovered CSS page without cached passes, use `make wpt-reftests FULL=1 DIRS=css`.

## Results by CSS folder

| Folder | All passes | All pages | Scored passes | Scored failures | Score |
|---|---:|---:|---:|---:|---:|
| compositing | 79 | 81 | 71 | 0 | 100% |
| css-align | 311 | 363 | 43 | 0 | 100% |
| css-anchor-position | 568 | 568 | 568 | 0 | 100% |
| css-animations | 211 | 225 | 211 | 0 | 100% |
| css-backgrounds | 646 | 674 | 598 | 0 | 100% |
| css-borders | 389 | 565 | 348 | 0 | 100% |
| css-box | 41 | 96 | 23 | 0 | 100% |
| css-break | 1,015 | 1,412 | 312 | 0 | 100% |
| css-cascade | 166 | 174 | 131 | 0 | 100% |
| css-color | 375 | 398 | 312 | 0 | 100% |
| css-color-adjust | 40 | 42 | 39 | 0 | 100% |
| css-color-hdr | 1 | 25 | 0 | 0 | — |
| css-conditional | 434 | 486 | 348 | 0 | 100% |
| css-contain | 634 | 639 | 614 | 0 | 100% |
| css-content | 82 | 90 | 57 | 0 | 100% |
| css-counter-styles | 272 | 443 | 84 | 0 | 100% |
| css-device-adapt | 5 | 7 | 4 | 0 | 100% |
| css-display | 269 | 278 | 139 | 0 | 100% |
| css-easing | 15 | 15 | 12 | 0 | 100% |
| css-env | 11 | 13 | 9 | 0 | 100% |
| css-exclusions | 0 | 12 | 0 | 0 | — |
| css-flexbox | 1,451 | 1,455 | 1,444 | 0 | 100% |
| css-font-loading | 39 | 40 | 39 | 0 | 100% |
| css-fonts | 491 | 580 | 398 | 0 | 100% |
| css-forced-color-adjust | 4 | 4 | 4 | 0 | 100% |
| css-forms | 6 | 27 | 0 | 0 | — |
| css-gaps | 71 | 682 | 71 | 0 | 100% |
| css-grid | 2,591 | 2,724 | 2,589 | 0 | 100% |
| css-highlight-api | 143 | 147 | 143 | 0 | 100% |
| css-image-animation | 12 | 23 | 0 | 0 | — |
| css-images | 536 | 564 | 436 | 0 | 100% |
| css-inline | 459 | 459 | 427 | 0 | 100% |
| css-layout-api | 9 | 143 | 0 | 0 | — |
| css-link-params | 1 | 9 | 0 | 0 | — |
| css-lists | 252 | 260 | 141 | 0 | 100% |
| css-logical | 90 | 92 | 90 | 0 | 100% |
| css-masking | 485 | 507 | 456 | 0 | 100% |
| css-mixins | 1 | 71 | 1 | 0 | 100% |
| css-motion-path | 1 | 1 | 0 | 0 | — |
| css-multicol | 723 | 738 | 648 | 0 | 100% |
| css-navigation | 6 | 27 | 3 | 0 | 100% |
| css-nesting | 49 | 49 | 49 | 0 | 100% |
| css-overflow | 703 | 1,073 | 590 | 0 | 100% |
| css-overscroll-behavior | 2 | 12 | 2 | 0 | 100% |
| css-page | 194 | 266 | 109 | 0 | 100% |
| css-paint-api | 8 | 119 | 8 | 0 | 100% |
| css-painting | 1 | 1 | 0 | 0 | — |
| css-parser-api | 0 | 1 | 0 | 0 | — |
| css-position | 377 | 425 | 293 | 0 | 100% |
| css-properties-values-api | 123 | 127 | 123 | 0 | 100% |
| css-pseudo | 309 | 369 | 268 | 0 | 100% |
| css-rhythm | 19 | 35 | 19 | 0 | 100% |
| css-ruby | 93 | 187 | 77 | 0 | 100% |
| css-scroll-anchoring | 61 | 86 | 12 | 0 | 100% |
| css-scroll-snap | 206 | 234 | 206 | 0 | 100% |
| css-scrollbars | 42 | 58 | 38 | 0 | 100% |
| css-shadow | 196 | 220 | 137 | 0 | 100% |
| css-shapes | 399 | 399 | 398 | 0 | 100% |
| css-size-adjust | 4 | 5 | 4 | 0 | 100% |
| css-sizing | 814 | 893 | 597 | 0 | 100% |
| css-style-attr | 16 | 16 | 15 | 0 | 100% |
| css-syntax | 25 | 54 | 3 | 0 | 100% |
| css-tables | 363 | 391 | 359 | 0 | 100% |
| css-text | 1,800 | 2,081 | 1,348 | 4 | 99.7% |
| css-text-decor | 394 | 396 | 390 | 0 | 100% |
| css-transforms | 932 | 936 | 932 | 0 | 100% |
| css-transitions | 140 | 156 | 138 | 0 | 100% |
| css-typed-om | 403 | 416 | 403 | 0 | 100% |
| css-ui | 1,036 | 1,093 | 194 | 0 | 100% |
| css-values | 414 | 558 | 337 | 0 | 100% |
| css-variables | 252 | 252 | 252 | 0 | 100% |
| css-view-transitions | 375 | 569 | 375 | 144 | 72.3% |
| css-viewport | 155 | 157 | 154 | 0 | 100% |
| css-will-change | 53 | 53 | 53 | 0 | 100% |
| css-writing-modes | 1,278 | 1,278 | 1,276 | 0 | 100% |
| css-zoom | 1 | 1 | 0 | 0 | — |
| CSS2 | 6,217 | 6,383 | 4,015 | 0 | 100% |
| cssom | 279 | 310 | 118 | 0 | 100% |
| cssom-view | 192 | 259 | 123 | 0 | 100% |
| fetching | 0 | 1 | 0 | 0 | — |
| fill-stroke | 1 | 5 | 1 | 0 | 100% |
| filter-effects | 350 | 478 | 245 | 0 | 100% |
| geometry | 32 | 32 | 32 | 0 | 100% |
| mediaqueries | 80 | 97 | 76 | 0 | 100% |
| motion | 158 | 158 | 158 | 0 | 100% |
| printing | 39 | 42 | 3 | 0 | 100% |
| selectors | 574 | 577 | 548 | 0 | 100% |
| WOFF2 | 298 | 298 | 0 | 0 | — |
| **Total** | **32,392** | **36,765** | **25,291** | **148** | **99.4%** |
