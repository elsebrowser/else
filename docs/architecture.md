# Else Browser architecture

The macOS app uses a native Swift interface and a browser engine written in Go.
One Go supervisor manages navigation, network requests and page processes for all tabs. Each document has a renderer. A document that runs JavaScript also
has a script worker.

When a tab navigates to a new document, the supervisor retains the tab’s
session. The new document gets its own renderer and script state.

![The app connects to EngineService and WorkerService. The shared supervisor exchanges page data with each tab’s workers over private pipes.](images/else-sandbox.svg)

## Opening a tab

The app connects to two macOS services using XPC. Both ends of each connection
[verify the other process’s signing identity](../mac/shared/PeerSigning.swift).
All windows share one EngineService connection. Each tab has its own WorkerService connection.

- [EngineService](../mac/engine-service/Launcher.swift) starts `else-engine` once for the app. The supervisor inherits the service’s network access. Each tab has separate command and event pipes and a control socket for cancellation and closure.
- [WorkerService](../mac/worker-service/Workers.swift) starts renderers, script workers and media helpers. It creates a socket pair for the tab. The app passes one end through EngineService to the supervisor.

The supervisor uses the socket to request workers. WorkerService returns pipe
descriptors so the supervisor can communicate directly with each worker.
Page data travels over these pipes. The [security model](security.md) describes
the privileges of each process and the launch protocol.

## Loading a document

1. The supervisor checks the destination and requests the document through the [HTTP client](../internal/network/client/client.go). It checks each redirect and accounts for response data against the page’s [resource limits](llms/rendering.md#resource-limits).
2. The supervisor assigns a renderer to the document. It can start a renderer before navigation to reduce startup time. The renderer parses the HTML, collects styles and scripts, and requests additional resources through the supervisor.
3. For a scripted document, the supervisor starts an Ekuma worker. The worker runs the scripts and returns a snapshot of the document object model (DOM). The renderer validates the snapshot before layout. The supervisor handles requests for modules and other resources.
4. The [layout engine](../internal/render/box/) computes the position and size of each box. The renderer paints rectangular regions of the page into pixel tiles. The supervisor checks each reply against the outstanding request before forwarding the pixels to the app.

The app displays the tiles and handles native controls, file selection and
downloads. Separate media helpers decode images and extract movie previews
from data supplied through pipes.

## Updating a page

When a click expands a menu, the existing [script worker](../internal/script/javascript/engine/session.go)
runs the event handler and reports any changes to the DOM. When scripts only
add or remove plain elements and text, or change classes and styles, the renderer
[changes the page in place](../internal/render/layout/edit.go) and paints what
differs. Otherwise it prepares the new document,
[reuses unchanged layout boxes](../internal/render/box/relayout.go) and
recomputes affected regions. A change to the viewport width can require a
full layout.

The [tile scheduler](../internal/supervisor/service/tiles.go) allows up to
four outstanding tiles and reserves up to 16 MiB for their pixel data. Two
paint workers can read the same display list. The app checks the layout
identity, dimensions and byte count of each [tile message](../mac/engine/EngineProtocol.swift)
before displaying it.

## Worker lifetime and failures

Each launch has a separate pipe called a lease. Closing the lease ends that
worker. A replacement worker has its own lease, so closing the old one cannot
terminate its replacement. Closing the tab’s control connection ends the
workers on that connection.

If a script worker stops, the renderer can continue displaying the last
usable document. If the renderer stops, the tab can no longer paint new
tiles for that document. Other tabs retain their own workers.

A supervisor exit disconnects all tabs. The app reconnects eligible regular tabs to one replacement supervisor using their last committed address and scroll position. It does not replay form submissions, private pages or download approvals. In-memory navigation history and layout caches belong to the old process.

The [supervisor](../internal/supervisor/service/session.go) reads renderer
standard error separately from page traffic. It keeps the first 8 KiB of the
latest nonempty diagnostic and the time the stream closed. The app can
request this information for a [local bug report](../mac/engine/ProcessEngine.swift).
The in-memory record expires with the tab and may contain private
page data.

The [worker launch tests](../mac/test/worker-launcher/main.swift) cover
lease handling, replacement and disconnection. The [supervisor tests](../cmd/else-engine/supervised_script_test.go)
and [signed app checks](../mac/test/smoke/engine/SandboxChecks.swift) cover failures
and interaction across tabs.
