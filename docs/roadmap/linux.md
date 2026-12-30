# Else for Linux

The first goal is a reproducible Linux command-line build. The next is a desktop browser that can display a page, follow links and recover from a renderer crash. Contributions and test reports are welcome at either stage.

## Test the command-line browser

The existing [CI workflow](../../.github/workflows/ci.yml) includes the Go and JavaScript unit tests on Ubuntu. We would also like to hear from people running Else on other distributions and on both x86-64 and ARM64.

With Go 1.27.5 or later and Make installed, run these commands from the repository root on Linux.

```sh
make build
bin/else-browser -version
make ci
```

If you have a local web server, try reading the same HTML page as text and rendering it as a PNG. Substitute the address of your local page.

```sh
bin/else-browser http://localhost:8080/
mkdir -p testdata/renders
bin/else-browser --png testdata/renders/linux.png --width 800 http://localhost:8080/
```

A page with headings, paragraphs, a form and a missing font family makes a useful first test. Check for missing glyphs, clipped text and overlapping controls.

## Desktop milestones

1. **Build and packaging.** Verify native builds on x86-64 and ARM64. Add a CLI build and an offline rendering check to Linux CI. Package the executable with its licence notices and test it on a clean installation.
2. **First window.** Compare Linux UI options for Wayland and X11, including keyboard input, accessibility, display scaling and compatibility with the no-Cgo build. Prototype one window that displays tiles from a local page and repaints on scroll and resize.
3. **Process isolation.** Port the [supervisor and renderer](../architecture.md) to Linux. Keep network access in the supervisor and restrict renderer and script worker access to files and sockets. Test these boundaries and crash recovery with local fixtures before enabling remote pages. The current [JavaScript launcher](../../internal/script/launch/sandbox.go) needs a Linux sandbox before page scripts can run.
4. **Browsing.** Add the address bar, links, history, tabs, text selection and forms. Test keyboard navigation, clipboard handling, input methods and screen readers.
5. **Distribution.** Test installation, upgrades and removal on multiple distributions. Check desktop integration, font discovery and rendering at different scale factors.

## How to help

[Open an issue or send a pull request](../../CONTRIBUTING.md). A useful first contribution is a small HTML file that reproduces a rendering difference on Linux. Include the Else commit, distribution, CPU architecture, Go version, commands and expected and actual results. For font issues, include the font names. For desktop tests, include the display server and scale factor.

If you would like to work on a desktop toolkit or sandbox, please open an issue outlining the proposed dependencies and how to test the prototype.
