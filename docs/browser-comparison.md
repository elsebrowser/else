# Else, Chrome, Safari and Firefox

Else runs layout and page JavaScript in separate processes. A supervisor handles network access for the tab. In Chrome,
Safari and Firefox, page scripts generally run in the same process as the
document they manipulate.

This comparison covers the signed macOS version of Else and typical desktop
configurations of the other browsers. Process placement varies by platform,
release and settings. The comparison describes how the browsers divide the
work of loading and displaying a page. It includes no performance measurements
or security rankings.

## From network request to display

| Browser | Network requests | Layout | Page JavaScript | Drawing |
| --- | --- | --- | --- | --- |
| Else | Per-tab Go supervisor | Go layout engine | Ekuma in a script worker | The renderer sends pixel tiles to the native app. |
| Chrome | Network Service | Blink | V8 in the renderer | Skia rasterises content and Viz combines surfaces. |
| Safari | WebKit Networking process | WebCore | JavaScriptCore in WebContent | WebCore produces layers for platform compositing. |
| Firefox | Necko, with work split between browser and socket processes | Gecko | SpiderMonkey in a content process | WebRender draws a scene from display lists. |

The diagrams group related tasks. A box can represent more than one process.
Blue indicates networking, green indicates scripting and layout, and purple
indicates drawing and display. Requests for additional resources and user
input travel in the reverse direction and are omitted.

![Else passes network responses to restricted workers and painted tiles to the app.](diagrams/else.svg)

![Chrome can combine surfaces from separate renderers for a page and its embedded frames.](diagrams/chrome.svg)

![Safari uses a shared networking process and WebContent processes for pages.](diagrams/safari.svg)

![Firefox sends Gecko display lists to WebRender and can place frames in separate content processes.](diagrams/firefox.svg)

## Process boundaries and embedded pages

In Else, a tab can retain its supervisor across several navigations. Each
new document gets a renderer. A script worker can stop while the renderer
continues to display the page. The [architecture overview](architecture.md)
describes how the supervisor starts workers and handles failures.

The choice of process for an embedded page is a separate issue.
[Chrome Site Isolation](https://www.chromium.org/Home/chromium-security/site-isolation/)
and [Firefox Fission](https://firefox-source-docs.mozilla.org/dom/ipc/process_model.html)
can place a cross-site iframe in a different process from its parent. The
browser coordinates input, navigation and drawing across the frame boundary.
[WebKit’s process overview](https://docs.webkit.org/Getting%20Started/Introduction.html)
describes a typical Safari tab with a WebContent process and shared
networking. The precise placement of frames depends on the configuration.

Else has limited support for cross-site frames. Its experimental support for hosts on the challenge allow list runs the child’s scripts in a separate JavaScript environment within the same worker process. The child can load classic scripts from other listed hosts, make anonymous requests to its own origin and exchange JSON-compatible messages with its parent. Direct interaction with the child and cross-origin transfer of message ports are unsupported. The two JavaScript environments share an address space.

### Process launch on macOS

Else uses two XPC services. EngineService starts the network-enabled
supervisor. WorkerService runs outside App Sandbox and starts helpers
with different restrictions. Its [launch protocol](security.md#worker-launch-and-communication)
limits requests to five predefined modes.

In Chromium, the [browser process](https://chromium.googlesource.com/chromium/src/+/main/sandbox/mac/seatbelt_sandbox_design.md)
supplies sandbox policy to child processes. [WebKit’s Cocoa launcher](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/UIProcess/Launcher/cocoa/ProcessLauncherCocoa.mm)
uses XPC. Firefox coordinates launches in the [parent process](https://searchfox.org/firefox-main/source/ipc/glue/GeckoChildProcessHost.cpp)
and applies [process-specific macOS policies](https://searchfox.org/firefox-main/source/security/sandbox/mac/Sandbox.mm).

## Networking and compatibility

Else checks requests in the tab supervisor. Chrome normally runs its
[Network Service](https://chromium.googlesource.com/chromium/src/+/main/services/network/README.md)
in a dedicated process. Safari shares networking and storage services
between pages. Firefox distributes networking across privileged components.

Else supports HTTP/1.1 and HTTP/2 over HTTPS for remote sites. It requires
TLS 1.3 or later and permits up to three redirects. A server that offers
only TLS 1.2 cannot deliver a page to Else. A fourth redirect ends the
request. Chrome, Safari and Firefox also [support HTTP/3](https://caniuse.com/http3),
which uses [QUIC over UDP](https://www.rfc-editor.org/rfc/rfc9114.html).

### A page that calls an API

Consider a page at `https://shop.example.com` that reads a product list
with `fetch()`. The address of the API affects whether the script can read
the response.

| API host | Relationship to the page | Else behaviour |
| --- | --- | --- |
| `shop.example.com` | Same origin, assuming the same scheme and port | The request follows the page’s same-origin policy. |
| `api.example.com` | Different origin on the same site | A read can succeed over HTTPS with the required CORS approval. Cross-origin requests omit cookies. |
| `api.example.net` | Different site | The ordinary page fetch policy excludes this destination, even if the server allows the shop’s origin. |

Chrome, Safari and Firefox implement the broader [CORS model](https://developer.mozilla.org/en-US/docs/Web/HTTP/Guides/CORS),
subject to content policy, credentials and privacy settings. In Else,
a product list can remain empty even when the page and its images load.
The [rules for scripts and embedded resources](llms/javascript.md#javascript-on-macos)
differ by resource type.

## How a click reaches the screen

When a script expands a menu in Else, its event handler runs in the existing
[Ekuma session](../internal/script/javascript/engine/session.go). The worker
returns changes to the document. The renderer checks the update, reuses
[unchanged layout boxes](../internal/render/box/relayout.go) and paints
the affected tiles. The [supervisor](../internal/supervisor/service/tiles.go)
checks each tile before passing it to the app.

The amount of work depends on the effect of the change. A menu overlaid
on an article can leave the article’s layout intact. Inserting the same
menu above the article can move every paragraph below it.

Other engines divide the drawing work differently.

- [Chromium’s rendering pipeline](https://developer.chrome.com/docs/chromium/renderingng-architecture) produces layout and paint data in Blink. The compositor can handle some scrolling and animations while the page’s main thread is busy.
- [WebKit](https://docs.webkit.org/Getting%20Started/Introduction.html) computes style and layout in WebCore. Platform compositing can move or blend existing layers without repainting their contents.
- [Firefox](https://firefox-source-docs.mozilla.org/gfx/RenderingOverview.html) converts Gecko’s frame tree into display lists. WebRender can retain and reuse parts of the resulting scene.

## JavaScript and browser APIs

The JavaScript engine executes the language. The browser supplies the DOM,
events, timers, network policy and [module loading](../internal/script/javascript/engine/modules.go).
In Else, Ekuma interprets page scripts. The native app also uses
[JavaScriptCore for form pattern validation](../mac/page/FormValidation.swift).

This distinction affects compatibility. For example, Else normally schedules
timers for up to 60 seconds after displaying a page and for three seconds
after an event. A dashboard that stops refreshing while idle may have
reached the browser’s scheduling limit even when its JavaScript ran
successfully.
