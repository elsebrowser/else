# Else for iOS

The first goal is to display a local HTML page on an iPhone using the Go engine, a UIKit interface and BrowserEngineKit extensions. The app should remain usable if the process rendering a page stops.

## First prototype

1. Set up a UIKit host and a web content extension using [Apple’s Xcode guide](https://developer.apple.com/documentation/browserenginekit/creating-browser-extensions-in-xcode). Check signing, entitlements and extension launch in the Simulator and on a development device.
2. Test linking a minimal Go renderer into the extension on arm64. Identify what the Swift interface needs from the Go toolchain and whether it can meet the project’s no-Cgo requirement. Keep the engine packages in pure Go.
3. Render a local document containing text and an image. Display the first tile in a scroll view, terminate the extension and reload the page in a new process.

## Process design

Use the [macOS architecture](../architecture.md) and [security model](../security.md) as a baseline. Adapt the Swift [Engine interface](../../mac/engine/Engine.swift) to the [BrowserEngineKit process model](https://developer.apple.com/documentation/browserenginekit/designing-your-browser-architecture). Keep page requests, results and cancellation consistent across platforms.

| Component | Proposed responsibilities |
| --- | --- |
| UIKit app | Tabs, navigation, history, user decisions and presentation of visible tiles |
| Networking extension | Requests, redirects, certificate validation, origin policy and resource limits |
| Web content extension | HTML, CSS, DOM and layout for one document. Test running Ekuma in a separate process. |
| Rendering extension | Evaluate drawing tiles, decoding media and sharing surfaces with UIKit |

Keep direct network access out of content processes. Validate messages, limit tile memory and discard replies from previous navigations. Verify that stopping a load cancels outstanding requests and closing a tab releases its workers.

## Milestones

- **Navigation.** Follow links between local pages, exercise back and forward navigation, then test HTTPS through the networking extension using the system trust store.
- **Reading.** Add scrolling, pinch zoom, rotation, font fallback and text selection. Check line breaks and tile edges at different display scales.
- **Interaction.** Run page scripts, edit forms and test keyboard resizing, copy and paste, and VoiceOver. Check that a script or renderer failure leaves other tabs usable.
- **Lifecycle.** Measure memory use on a device. Test backgrounding, memory pressure, process termination and restoration without displaying stale content.

Use local fixtures and saved recordings to compare the same pages on iOS and macOS. Run the shared Go and JavaScript tests and check that the macOS app still builds when extracting shared code.
