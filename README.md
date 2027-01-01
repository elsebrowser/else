# Else Browser

Else is an open-source, independent browser built from scratch in Go, with privacy and security in mind.

[![Download Else](docs/images/download-else.svg)](https://github.com/elsebrowser/else/releases/latest/download/Else-macarm64.zip)

Alpha · Apple Silicon · macOS 26 or later

<p align="center">
  <a href="docs/images/else-nasa.webp"><img src="docs/images/else-nasa.webp" width="49%" alt="Else on macOS displaying the NASA homepage"></a>
  <a href="docs/images/else-wikipedia.webp"><img src="docs/images/else-wikipedia.webp" width="49%" alt="Else on macOS displaying Wikipedia’s article on web browsers"></a>
</p>

## Status: Alpha

**Else is in alpha.** It handles simple pages well, but some sites render incorrectly or fail to load. While it supports logins, I recommend trying it on public pages and avoiding sensitive accounts for now. It certainly should not be used for banking or any activities of a sensitive nature, due to its relatively new codebase. A security review has been run with AI tooling, but this doesn't guarantee correctness.

- **[Release 0.1.0](https://github.com/elsebrowser/else/releases/tag/v0.1.0)**
- **[Latest CSS test report](https://github.com/elsebrowser/else/blob/wpt-scores/README.md)** · GitHub Actions publishes results from the CSS Web Platform Tests on `main`.

## Why Else?

I started Else because I want people to have more choice over the software they use to access the web. A small number of companies develop the engines behind most browsers. My aim is to build an independent, general-purpose browser that its users can inspect, change and help maintain.

Else is open-source (GPL3) and free and always will be.

## Installation

Unzip the download and move Else.app to Applications. To update, quit Else and replace it with the latest download.

### Build requirements

- Git 2
- Go 1.27.5
- Make
- Swift 6, Clang and the macOS SDK, all available with Xcode
- An Apple Development signing identity to run the app

Please respect the licence and our trademark policy when distributing your own builds (see below).

## Build and test

Clone the repository, then run the build commands from its root directory.

```sh
git clone https://github.com/elsebrowser/else.git
cd else
```

### macOS app

In Terminal, list your code-signing identities.

```sh
security find-identity -v -p codesigning
```

Copy the 40-character hash beside your Apple Development identity. Replace the placeholder below with that hash and run both commands in the same Terminal window.

```sh
export MAC_IDENTITY="<your signing identity hash>"
make run
```

Else opens a built-in welcome page. Press Command-L, type `example.com` and press Return. Use `make open-mac` to reopen the app without rebuilding.

If you don’t have a signing identity, `make compile-mac` checks that the app compiles. To try the engine, use the command-line browser below. See the [macOS build guide](docs/llms/macos.md#native-macos-app) for more options.

### Command-line browser

```sh
make build
bin/else-browser example.com
```

This prints the page as text in your terminal. Use `bin/else-browser -i example.com` to follow numbered links interactively. This command-line browser is an experiment and I don't expect to develop it much as the main focus is the graphical browser.

### Tests

Run `make ci` for the Go and JavaScript unit tests. The [test guide](test/README.md) covers integration tests and Web Platform Tests.

## Security and privacy

Else deliberately leaves out WebGL and WebGPU. This limits how websites can use graphics hardware to fingerprint your device and keeps web pages from running their own shaders on your GPU. Some games, maps and 3D applications may not work as a result.

In the signed macOS app, the document renderer and JavaScript engine run in separate sandboxed processes. Neither has direct network access or general access to your files. One Go supervisor checks network requests for all tabs against each page’s permissions. A separate sandboxed process decodes media.

Remote pages require HTTPS with TLS 1.3 or later. Else never retries a failed HTTPS request over HTTP. For local development, Else accepts explicit HTTP URLs on `localhost` and loopback IP addresses.

Continuous activity logging is off by default. For debugging, `make run-log` builds and launches the app with logging enabled. The local file `log/activity.log` can contain browsing details. Run `make run` again to turn logging off. See [local bug reports](docs/llms/macos.md#local-bug-reports) for details.

- The [architecture overview](docs/architecture.md) follows a page from navigation to display.
- The [security model](docs/security.md) describes which resources each process can access.
- The [browser comparison](docs/browser-comparison.md) covers how Else, Chrome, Safari and Firefox divide this work.

## Use of AI

I’ve used large language models extensively to develop Else. I use [Web Platform Tests](test/wpt/README.md) and Test262 to check specific behaviours against web standards and compare screenshots of saved pages with Chrome to find rendering differences. These checks help identify regressions as I implement features such as CSS layout. I expect to continue to use AI to develop the browser, and welcome AI contributions, though contributions should be small and focussed. See below.

## Contributing

Forks are welcome. If you improve Else, I’d appreciate a pull request. A single well-tested fix is a good contribution.

The [roadmap](ROADMAP.md) outlines current priorities, including plans for a [Linux desktop browser](docs/roadmap/linux.md) and [iOS](docs/roadmap/ios.md). The [contribution guide](CONTRIBUTING.md) covers bug reports, pull requests and how to investigate a failing Web Platform Test.

Contributions should be small and focussed, particularly for your first contribution. Each contribution should ideally have an issue for discussion before you start writing code.

## Licence

Else Browser is licensed under the [GNU General Public License, version 3 only](LICENSE) (`GPL-3.0-only`). Third-party components retain their respective licences. The [trademark policy](TRADEMARKS.md) covers the Else Browser name, logo and app icon. If you distribute your own build, please use a different name and icon. Please contribute to browser development if possible so we can all benefit rather than forking.

## Acknowledgements

Thanks to

- Hajime Hoshi for [Ekuma](https://github.com/hajimehoshi/ekuma), the Go engine that runs JavaScript in Else.
- The [Go](https://go.dev/) contributors for the libraries Else uses to parse HTML, lay out text and draw pages.
- The [Web Platform Tests](https://web-platform-tests.org/) contributors for helping independent browsers like Else check their support for web standards.
- Andy Balholm and the Brotli contributors for the [Go Brotli library](https://github.com/andybalholm/brotli) that Else uses to decompress web content.
