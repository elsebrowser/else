# Else for macOS

Else is a native macOS browser with a Swift and AppKit interface. The app
manages windows, tabs, browser storage and downloads. Each tab has a Go
supervisor that handles navigation and network requests. Separate processes
render documents, run JavaScript and decode media.

The [architecture overview](../docs/architecture.md) follows a page from
navigation to display. The [security model](../docs/security.md) describes
which resources each process can access. The [browser comparison](../docs/browser-comparison.md)
covers how Else, Chrome, Safari and Firefox divide this work.
