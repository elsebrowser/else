# Security model

This document covers the signed macOS app. The command-line browser,
standalone tools and builds for other operating systems have different
process and sandbox configurations.

Else treats web content and worker replies as untrusted input. The
[process architecture](architecture.md) separates page rendering and
script execution from network access, file selection and process creation.
The shared supervisor enforces network policy. The native app handles access
to user files. WorkerService controls which processes a tab can start.

## Process privileges

| Process | Restrictions and responsibilities |
| --- | --- |
| [Else.app](../mac/app/App.entitlements) | Runs in App Sandbox without an outbound network entitlement. Handles browser storage, user-selected files and Downloads. |
| [EngineService](../mac/engine-service/Service.entitlements) | Runs in a separate App Sandbox with outbound network access. Starts one supervisor for the app. |
| `else-engine` | Inherits EngineService’s sandbox. Handles requests, redirects, cookies and resource limits separately for each tab. Tab sessions share an address space. |
| [WorkerService](../mac/worker-service/Workers.swift) | Runs outside App Sandbox. Starts bundled workers, transfers pipe descriptors and manages worker lifetimes. |
| [`else-renderer`](../internal/supervisor/service/renderer.sb) | Parses and paints a document under a profile that denies access by default. |
| [`else-js`](../internal/script/launch/worker.sb) | Runs page scripts under a separate profile. Sends requests for resources to the supervisor. |
| [`else-media`](../mac/media/Media.entitlements) | Decodes images and movie previews in App Sandbox without a network entitlement. Uses private temporary storage for movie data. |

WorkerService is a trusted component. It runs outside App Sandbox so it can
launch helpers with different restrictions. The renderer and script worker
use the deprecated macOS `sandbox-exec` utility. Their profiles allow the
executable, system loader support, system information queries and a fixed
set of system fonts. They grant neither general file access nor direct
network access.

## Worker launch and communication

The app and both XPC services [verify peer signing identities](../mac/shared/PeerSigning.swift).
Each tab has its own WorkerService launch connection. A request consists of one byte
selecting a predefined mode. WorkerService chooses the executable, arguments
and sandbox profile from the bundle. It clears the child’s environment and
sets its working directory to `/`.

| Mode | Worker | Descriptors returned to the supervisor |
| --- | --- | --- |
| 1 | Document renderer | Input, output, lease, standard error |
| 2 or 3 | Image or movie decoder | Input, output, lease |
| 4 or 5 | Classic or module script worker | Input, output, lease |

The [sender](../mac/worker-service/Workers.c) transfers descriptors over a
local socket. The [receiver](../internal/lib/worker/channel_darwin.go) checks
the acknowledgement, message structure and descriptor count. It closes
descriptors on rejection and marks accepted descriptors close-on-exec.
WorkerService passes the renderer’s diagnostic pipe to the supervisor
without reading its contents.

Each connection supports up to eight workers at once. An invalid mode or an
attempt to exceed the limit closes that connection. Closing a worker’s lease
terminates that worker. Loss of the connection terminates all its workers.

## Web requests and local data

The [network client](../internal/network/client/client.go) requires HTTPS
with TLS 1.3 or later for remote requests. It permits explicit loopback HTTP
for local development. It allows up to three redirects and checks each
destination. The supervisor applies the [document’s origin and resource rules](llms/javascript.md#javascript-on-macos)
to requests from page scripts.

Else sends Fetch Metadata for the request destination, mode and site relationship. It sends `Sec-Fetch-User: ?1` on user-activated navigations and `Upgrade-Insecure-Requests: 1` on document and frame navigations. An enforced `upgrade-insecure-requests` policy upgrades HTTP resource and form targets to HTTPS before the usual origin and resource checks. Failed HTTPS requests never fall back to HTTP.

A graphical page load has a shared budget of 30 seconds, 200 requests and
64 MiB of response data after decompression. Individual resources have
[additional limits](llms/rendering.md#resource-limits). A download requires user
approval and has a separate limit of 512 MiB after decompression.

The [cookie store](../mac/storage/CookieStore.swift) encrypts persistent
cookies with AES-GCM using a key stored in the macOS Keychain. Local bug
reports can include renderer diagnostics. Page recordings and HTTP archives
can contain private URLs, headers and response bodies.

## Script execution and native code

Ekuma interprets page JavaScript without a just-in-time compiler. Else sets
the [script locale](../internal/script/javascript/engine/run.go) to `en`
and exposes the same value through `navigator.language` and
`navigator.languages`. The [module scanner](../internal/script/javascript/engine/modules.go)
and [worker runtimes](../internal/script/javascript/engine/workers.go) use
the same locale.

The Go build disables Cgo. The runtime and dependencies still include
assembly and native system interfaces. On Apple silicon the Swift executables
use the pointer-authenticated arm64e ABI. The Go executables use arm64.
Hardening settings therefore differ between executables in the same bundle.

## Scope of the checks

The [build script](../cmd/else-engine/build-renderer.sh) checks the dependency
graphs of the renderer and script worker. [Bundle checks](../mac/test/sandbox/check-supervised.sh)
inspect signatures, entitlements, architectures, helper locations and
sandbox profiles. [Runtime probes](../internal/supervisor/service/isolation_darwin_test.go)
exercise selected file and network restrictions against an unrestricted
control process.

These checks cover specific operations and build configurations. They do
not establish that every possible memory mapping or system call is blocked.
A separate JavaScript environment within a worker also shares that worker’s
address space. Else does not provide a separate operating-system process for
every cross-site frame.
