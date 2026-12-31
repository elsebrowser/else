# Else for macOS

Remote pages require HTTPS with TLS 1.3 or newer. For local testing, use an explicit loopback URL such as `else-browser http://localhost:8080`. Bare names still use HTTPS.

Else Browser accepts UTF-8 HTML, Markdown, plain text, RSS and Atom. Direct links to `text/markdown` documents open in **MD**, as do `.md` files served as `text/plain`. Other plain text is displayed literally.

Use the View menu or press ⌘1 for HTML, ⌘2 for Markdown or ⌘3 for plain text. Only formats available for the current page are enabled.

Settings → Security → Allow JavaScript by default sets the fallback for sites without an exception. Press **⌘J**, click the **JS** indicator or choose Privacy → Allow JavaScript on This Site to toggle permission for the exact hostname. A crossed-out indicator means scripts are off. Settings → Security lists the exceptions and lets you remove them. Private tabs inherit saved rules and keep their own changes until the last private window closes.

Press **⇧⌘J** to grant or end temporary access. The grant stays in the current tab until it changes hosts, unloads or closes. Both shortcuts reload the active HTML page once it has finished loading and are unavailable on form results. Reload other tabs to apply changes. The supervisor checks the final hostname after redirects and before restoring a saved layout. Launching with `-no-js` keeps JavaScript off for that run.

Settings → Security blocks inline HTML event handlers such as `onclick` and `onload` by default. Scripts can still register listeners and assign functions to event properties. The separate option to block dynamic JavaScript compilation through `eval()` and function constructors is off by default. Both preferences apply to regular and private windows on the next page load. A page’s Content Security Policy can still block either feature.

The macOS toolbar opens HTML pages in **HTML**. **TXT** extracts plain text locally, with numbered links and a reference list. **MD** uses a same-origin Markdown alternative advertised by an HTML `<link rel="alternate">` or HTTP `Link` header when available. Otherwise Else converts the original HTML locally, preferring the main section. Content added later by JavaScript may be missing. **JSON** appears for advertised same-origin JSON alternatives and shows indented, syntax-highlighted data. Else fetches advertised alternatives on demand. Switching views keeps the original URL and history position. Selecting **MD** or **TXT** keeps that view in the tab across navigation and reloads until you choose another format. Built-in pages and pages without the selected format use their default view.

Open a feed directly or choose **RSS** when a site advertises a feed. Else follows the first advertised feed link and displays article text and links using the Markdown stylesheet. The address bar shows the feed URL. Use Back to return to the site. Click the star or press Command-D in this view to subscribe or unsubscribe without changing favourites.

On recognised Google and DuckDuckGo searches, the local **MD** view shows organic links and snippets under **Results**. **AI** appears when Else can extract an overview. Switching panels uses the local snapshot without contacting the search provider or visiting result links. Settings → Reading lets you edit the [reader stylesheet](../../internal/browser/reader/reader.css), including the search rules.

## Native macOS app

The app requires macOS 26.0 (Tahoe) or later. Build with Go 1.27.5 or later, Make and a Swift 6 toolchain with the macOS SDK. Export [`MAC_IDENTITY`](macos.md#app-sandbox) for targets that sign the app.

- `make compile-mac` compiles the app, services and helpers in `tmp/Else.app.build/` without a signing identity. It leaves the app bundle untouched.
- `make mac` runs `compile-mac`, assembles `bin/Else.app`, then signs and verifies it. The default app uses one supervisor for all tabs and a restricted renderer per document.
- `make run` (also `make run-mac`) compiles, quits the running copy of the target app, then installs, verifies and opens the new build. If the app takes more than five seconds to quit, the build forces it to close. You can run it directly from a fresh checkout or after `make compile-mac`.
- `make open-mac` opens the existing build without rebuilding or signing it.
- `make test-mac` runs the signed supervised suite, native site comparisons and hidden AppKit window checks.
- `make package-mac` creates `bin/else.zip` for the build Mac’s architecture. The app is signed with `MAC_IDENTITY` and includes the engine. It needs no Go toolchain at runtime. Packaging does not notarize the app.

Repeat builds reuse compiled binaries and Swift objects under `tmp/`. For a fresh native build, remove the matching `.app.build` directory there before running `make mac`. The Swift compiler runs up to six jobs at once. Use `make mac SWIFT_JOBS=4` to change that limit.

The app opens an embedded article at `else:welcome`. About Else in the app menu opens `else:about`, which shows the version, release links, licences and shortcuts to Help, Privacy and bug reporting. Press Command-L to enter a hostname or HTTPS URL. Use Command-[ and Command-] for history. With the page focused, Command-Left goes back and Command-Right goes forward. Use Command-R to reload and Command-period to stop. Tab moves through links and Return follows one. Drag to select, Command-C to copy, Command-F to find and Command-G to repeat the search. Command-T and Command-N open a tab or window with its own Go session. If a tab is already open, new tabs and windows start on Favourites. Command-W closes it. If the engine disconnects, Command-R starts a new session for that tab and retries the page. Other tabs keep their history.

Use ⌘+ (or ⌘=) and ⌘− to zoom from 50% to 400%. The View menu has the same controls. The footer shows the window size in points and the page zoom. Zoom reflows the current document without fetching it again.

Regular tabs share zoom by hostname. For example, changing zoom on `example.com/news` also applies to `example.com/search?q=else`, while `docs.example.com` has its own setting. Else remembers the hostname and percentage across launches even when history and window sessions are off. ⌘0 restores 100% and removes the zoom setting for that host. Clear Browsing Data removes all website settings. Private tabs ignore saved settings and keep zoom changes local to the tab.

Toggle the developer panel with the speedometer button or Option-Command-I.

- **Performance** shows the main fetch, parse, resource and style preparation, layout, paint, text and link geometry, transfer and view update times. Startup and navigation end when Swift receives the first accepted frame. Transfer includes decoding the reply header and reading the remaining pixels. The last layout and geometry times stay visible during scroll-only paints. CPU (100% per core) and resident memory are sampled once a second while Performance is visible. Peak RSS is the highest sample since opening the panel. Performance highlights page peaks until the next navigation. Layout triggers a warning at 250 ms and becomes severe at 1 s. A single paint or geometry pass triggers at 100 ms and becomes severe at 500 ms. These timings are tracked even with the panel closed. While sampling, the tab’s Go helper triggers a warning at 256 MiB resident memory or 90% CPU sustained for 5 seconds. Severe thresholds are 512 MiB and 180% CPU for 5 seconds.
- **Source** (Option-Command-U) shows the original UTF-8 response body.
- **DOM** shows the parsed tree. Expand a node or select it for details.
- **Styles** follows the DOM selection and shows the engine’s computed CSS for the current viewport. Relative values may still depend on the containing box.
- **Console** shows script messages and policy errors as they arrive during navigation. Opening the panel mid-load includes earlier messages from the same navigation.
- **Network** lists requests as they finish or are blocked during the current navigation, including redirects, status, bytes read after decompression, elapsed time and failures. Click a column heading to sort and click again to reverse the order. Waterfall sorts by start time. Select one or more requests and press Command-C or right-click to copy tab-separated rows with headings in display order. The Cookies column shows counts sent (↑), received (↓), accepted (✓) and rejected (×). It sorts by received count. Accepted counts include valid deletions. The JavaScript column distinguishes local hits from 304 revalidations and identifies scripts checked against the catalogue. Select a row for estimated savings based on the original body transfer size. Requests stopped by domain blocking show **Blocked** and the matching rule. The Diagnostics column shows why this response's cookies were rejected, including missing Secure, invalid domains and cross-origin resources. Reasons omit cookie names and values. Select a row for the full message. URLs in this panel omit credentials, queries and fragments. Same-origin page resources receive an origin-only `Referer` such as `https://example.org/`. This is checked again on each resource redirect. Cross-origin resources and direct navigation requests omit the header.

Inspection uses the current tab’s retained data without refetching the page.

The renderer lays out the final document snapshot. The supervisor validates the replies and forwards RGBA pixels, link bounds and text positions to AppKit. The [CSS and image support](rendering.md#render-a-page) also applies to the native app.

### Forms and browsing data

Native forms support GET and URL-encoded, multipart or plain-text POST. Submit buttons can override the action, method, encoding and validation. The Mac file picker supports multiple files. Multipart POST sends their contents. Other encodings send only filenames. Each submission can upload up to 100 MiB across all files. The 4 MiB JSON command limit applies to metadata and text fields separately from the file contents.

The app reads selected files in chunks of up to 64 KiB and sends them through the engine pipe as the HTTP client consumes them. Only the app opens local files. Uploads use no temporary copies. The progress indicator tracks bytes passed to the engine. Use Stop to cancel. Uploads have a 30-minute deadline and the browser does not automatically replay a streamed body on redirects that require a second POST.

The app checks required fields, email and URL syntax, patterns, UTF-16 length, numeric and calendar ranges, and step alignment before submission. The app passes HTML patterns to the system JavaScriptCore regular expression constructor with the Unicode sets flag. This does not enable page scripts.

Form actions must stay on the page’s origin. After a POST without a streamed upload receives a 303 response, Else can follow bodyless GET redirects within the same HTTPS site. Each redirect uses the cookies that match its destination. All other form redirects must stay on the page’s origin. The browser also enforces the page’s CSP form-action restrictions. Passwords require HTTPS and POST. The browser blocks links and redirects to other local origins. To open a local service, enter localhost or a literal address. Other hostnames must resolve to a public address.

Press Command-L and type `!` to see local commands. Keep typing to filter the list. Use the arrow keys to select a command, Tab to complete it, or Return to run it. Click a suggestion to run it. Escape dismisses the list. Command suggestions also work in private windows and with history disabled.

- `!help` opens the offline [Else manual](../../cmd/else-engine/help.html) in a new tab. Type `else:help` to open it in the current tab. Choose a topic from the sidebar and use Back and Forward to revisit sections. Help → Browser Compatibility opens `else:help/compatibility` directly.
- `!cert` shows the current page’s HTTPS certificate. Click the lock on the left inside the address bar to see the same details. Local pages have no lock.
- `!cookies` opens the Cookies section of Settings in a new tab.
- `!css` opens a live CSS editor for the current HTML page’s exact host. Edits save automatically to User stylesheets and update the current tab without reloading. Clear the editor to remove the host override. Global and path-specific rules still apply.
- `!count` shows paragraphs, words, letters, characters and estimated reading time at the top of the page. It counts the selection or, with no selection, the entire rendered page. Each nonempty text block counts as a paragraph.
- `!favourites` opens `else:favourites` in the current tab. Search by title or address, click a site to open it, or choose Remove.
- `!history` opens `else:history` to search, revisit or remove saved visits.
- `!images` shows thumbnails and dimensions of images already loaded on the page. Right-click an image on the page to copy it or save a still PNG to Downloads. Else uses the decoded image beneath the pointer, even through a transparent overlay.
- `!links` lists unique link addresses on the current page. Filter the list as you type, or start with a filter such as `!links github.com`. Select a result and press Open to follow it.
- `!network` groups recorded requests by hostname for the current navigation. Contacted counts HTTP responses excluding local cache hits. Blocked counts requests stopped by domain rules. Try `!network example.org` to filter the list. Block and Unblock edit the Security deny list for all sites, including private tabs. A host rule includes subdomains. An `@@host` exception overrides network rules including EasyList for that exact host. Reload and run the command again to refresh the counts.
- `!remind 2h Read this` schedules a local macOS notification. Click it to reopen the page. Use `m`, `h` or `d` for minutes, hours or days. The note is optional. Run `!remind` to list or cancel pending reminders. macOS stores the full address with each reminder, including across restarts. Else asks before saving private or potentially sensitive addresses.
- `!rss` opens `else:rss` to read all subscriptions together or choose one feed, filter unread articles and mark articles read or unread. Else stores up to 100 articles per feed locally for offline reading. Refresh is manual by default. Settings → General also offers hourly, daily and weekly checks. Else checks for due updates at launch and while running, without cookies. Import OPML adds HTTPS subscriptions. Export OPML saves the full feed addresses, including any tokens, to Downloads.
- `!tabs` (⇧⌘T or `else:tabs`) searches open tabs across windows, most recently used first. Try `!tabs github` to filter by title or address. Click a row or use the arrow keys and Return to switch. Regular and private tabs have separate lists.
- `!settings` opens `else:settings` (Command-comma).

Press Escape or click the close button to dismiss a result. Type `else:commands` for the full offline [Markdown guide](../../cmd/else-engine/commands.md). Else reserves leading `!` for commands. Unknown commands stay local.

Select the address bar and click the star inside its right edge or press Command-D to add or remove the current page from Favourites. The Favourites menu and `!favourites` use the same local list, including existing bookmarks. The browser asks before saving a form result or a URL with a query or fragment. History keeps up to 250 recent addresses, including query strings, which can contain search terms or access tokens. It skips form results and addresses with fragments. Favourites and history are local JSON files in the app’s Application Support directory. Turn off Remember History in the History menu to stop saving visits and showing suggestions.

Type in the address bar to see matching URLs and page titles from local history. Click a result or select it with the arrow keys and press Return. Tab completes the selected address (or the first match) without opening it. Escape dismisses the list. With no selection, Return opens a typed domain, IP address, localhost or explicit URL. Other words and phrases go to DuckDuckGo's HTML search. Use an explicit URL such as `https://intranet/` for a single-word host. Suggestions stay local, and a failed navigation never triggers a search.

Open else → Settings… (⌘,) or type `else:settings` to manage history, window sessions and browsing data in a local tab. Choose Cookies to see saved and tab-only cookies, 20 at a time. Enter a website or cookie name and press Return to search. You can inspect expiry, scope and flags and remove individual cookies. Values stay hidden. Use Refresh to pick up changes from open tabs.

Settings → Reading → User stylesheets applies to regular and private tabs. Choose **All websites** for global CSS or **Specific website** for an exact host and optional path, such as `www.google.com/search`. Else ignores the query and fragment and applies matching styles in global, host and path order. Use `!important` to override page styles. Save the stylesheet and reload open pages. CSS changes appearance. Domain blocking controls requests.

Choose **Markdown** to edit the stylesheet for Markdown documents and MD views. Save the stylesheet, then reload the document or switch away from MD and back. Restore default returns to the bundled stylesheet.

Settings → Security → Use trusted fonts only limits pages to fonts bundled with Else or supplied by macOS. Reload open pages after changing it. Else always uses trusted fonts for built-in pages. With the setting off, web fonts can still draw misleading shapes even though Else ignores their substitution rules.

Settings → Security → Domain blocking controls [EasyList](https://easylist.to/) and the additional tracking rules shown on the page. Filtering applies to subresources and redirects. You can still navigate to matching sites. Cosmetic filters collapse ad slots in the visual layout while leaving the DOM and script measurements intact. Reload after changing the preference.

The build embeds [network rules](../../internal/lib/policy/easylist.txt) and [cosmetic rules](../../internal/lib/policy/selectors.txt) from [The EasyList authors](https://easylist.to/) under [CC BY-SA 3.0](../../internal/lib/policy/LICENSE-EasyList). To refresh them, save the [published list](https://easylist.to/easylist/easylist.txt) and run `go run ./split < /path/to/snapshot.txt` from `internal/lib/policy`. Check the version header, run the filter tests and rebuild. The browser never fetches list updates. Local additions live in separate files.

Else supports domain and URL patterns, resource types, third-party and domain restrictions, exceptions, and cosmetic rules using supported CSS. It skips unsupported modifiers and extended rules such as procedural filters, popup blocking, rewrites and CSP injection.

To benchmark filtering offline, set `ELSE_BBC_HTML` to the absolute path of a saved BBC News HTML response and run `go test ./internal/render/graphics ./internal/lib/policy -run '^$' -bench 'BBCFilters|CompileEasyList|IndexGeneric' -benchmem`. The page benchmark replays resource decisions and visual filtering at 1280 CSS pixels. Index construction is measured separately.

In History, enable Save Window Sessions to keep window sizes and positions, tab order, eligible addresses, zoom and reading positions. Choose Reopen Previous Windows to restore a session manually or enable Restore on Launch. The hostname’s zoom setting takes precedence over the tab’s saved zoom. Saved sessions can contain up to 1,000 tabs in 50 windows. Full addresses include queries and fragments, which can contain search terms or access tokens. Private tabs and form results are excluded.

Every five minutes, if more than ten tabs are loaded, Else unloads tabs hidden for at least an hour, oldest first, until ten remain or no tabs meet the age threshold. A macOS memory warning can unload three inactive tabs immediately. Critical pressure unloads all inactive tabs, including unfinished loads. Selecting an unloaded tab reloads the page and attempts to restore the reading position. The page can change, and unsaved edits, script state, tab-only cookies and Back/Forward history are lost.

Choose File → New Private Window (⇧⌘N). A purple Private label appears in the footer. New tabs in that window are private too. Each has its own in-memory cookies and cache, with no access to the saved cookie archive. Private visits stay out of saved history, address suggestions and window restoration. Closing the tab ends its session. Favourites, feed subscriptions, reminders, downloads and reports you explicitly save remain available. Private browsing does not hide traffic from websites or network operators.

In `!cookies`, the optional cookie opt-out applies to regular and private tabs independently of Allow cookies. Else tries a single visible rejection on recognised OneTrust and Cookiebot banners and checks the provider’s reported categories. Right-click the address bar to see the result or reveal the informational notice on pkg.go.dev. A saved choice must be changed on the site itself. In `!network`, Cookie writes blocked counts parseable HTTP response cookies denied by policy, excluding script writes and requests blocked before a response.

The native app stores cookies only over HTTPS and treats them as Secure. Cookies without a Domain stay on the host that set them. An explicit, valid Domain shares the cookie across that domain and its subdomains on the same HTTPS port. Partitioned cookies remain host-only. Cross-origin subresources cannot send or set cookies. Cookies with a future Expires date or a positive Max-Age are shared across regular tabs on navigation and saved in an AES-GCM encrypted file in Application Support. Else Browser generates a random 256-bit key on first save and keeps it in macOS Keychain. The supervised app supplies saved cookies for each origin as the supervisor navigates, including redirects and history traversal. For same-origin submissions it sends those records before any upload bytes. Website renderers receive no cookie records. The local Settings renderer receives only the visible page of cookie metadata when you open Manage cookies. Opening the bundled welcome page skips the cookie archive. Loading a website, including a restored tab, or viewing saved cookies in Settings can prompt for Keychain access if an archive exists. For the “Else cookie encryption key” prompt from Else, choose **Always Allow** to remember the grant. **Allow Once** lasts for one request. If you cancel or deny access, relaunch Else to try again. Developer and sandbox builds use separate keys and files. When Keychain access fails, the app reports the problem and never writes unencrypted cookies. Session-only cookies stay in memory in each tab.

The HTTP cache keys GET requests by the full URL including the query string and omitting the fragment. It separates responses by a digest of the outgoing cookies unless the server explicitly marks the response public. Private responses and responses with `Vary: Cookie` always use the digest. Responses with `no-store` bypass storage. A cacheable response can set cookies, including during revalidation. The cache omits `Set-Cookie` so a later hit cannot replay a cookie change.

Regular windows reuse cacheable HTTPS scripts, modules and fonts across tabs and launches within the same top-level origin. The disk cache separates user agents and resource types. Both memory and disk distinguish requests by Accept, Accept-Encoding, Origin, Access-Control-Request-Headers and Access-Control-Request-Method. Unsupported Vary fields prevent caching. Requests with cookies or authorization and responses with Set-Cookie, private or Vary: Cookie stay off disk. The script and font caches hold up to 64 MiB and 32 MiB respectively, each with a 512-file limit. Else evicts least recently used files first. Clear HTTP Cache and Clear Browsing Data remove both caches.

Else checks disk entries for corruption. For the exact JavaScript URLs in the [bundled catalogue](../../internal/network/client/catalogue.go), Else also checks the SHA-384 digest and rejects redirects and mismatches. Page security and integrity checks still apply on cache hits. Catalogue entries follow the same origin partitioning as other scripts.

Settings → Security counts script and module downloads, requests avoided by fresh cache hits, 304 revalidations, verified library loads and blocked catalogue mismatches in regular tabs. The byte estimate includes both fresh hits and revalidated bodies, using the original transfer size before decompression and excluding headers. Only fresh hits count as avoided requests. Else saves totals for the current user. Clear Browsing Data resets them.

Each native tab can retain up to 32 MiB of decoded raster pixels alongside its 16 MiB HTTP cache. The Go supervisor provides a further 16 MiB response cache and 32 MiB decoded image cache shared by regular tabs. Only explicitly public HTTPS stylesheets, images, fonts, scripts and modules without Set-Cookie or Vary: Cookie qualify. The shared cache separates top-level origins, user agents and request variants. Documents, private windows and offline replays stay outside this pool. A repeat load must pass the usual resource checks and match the cached response and decode width. A 304 can keep pixels for the same variant. Hits still count against the new page's pixel budget. Evicting a response also releases its cached pixels. Memory pressure can drop the pixels independently. Open pages keep the images they display.

For Back and Forward, each native tab retains up to ten inactive visits and their vertical scroll positions. The Go supervisor manages one estimated 512 MiB budget for idle renderers and shared layout snapshots across all tabs. Each tab can keep up to three idle renderers for Back, Forward, reload and link visits. The supervisor evicts shared snapshots before idle renderers and keeps active layouts outside this budget. Regular tabs with JavaScript disabled can share identical HTML bytes after independently fetching a cookie-free HTTPS document. Renderers and visit state stay with their original tab. Back and Forward restore the exact visit and its scroll position. When its layout has been evicted, a retained visit rebuilds from the original document without a network request for the HTML. Their assets use the normal HTTP cache. Reload checks the document with the server and reuses fresh subresources. The same tab can also reuse its static layout and available tiles when the final URL and HTML hashes match and the rendering inputs and policies are unchanged. Scripted reloads start a fresh JavaScript worker. If both the original and fresh scripts leave the DOM unchanged, the supervisor can reuse the active layout after checking the document, settings and resources. A script edit or control interaction requires a fresh layout. Stale entries with validators still require a server check. Form results and documents marked `no-store` are excluded. Changes to the document's cookies or domain blocking setting prevent restoration. Memory pressure and clearing the cache release all inactive pages.

Regular tabs can reuse a flat layout after independently loading and preparing a cookie-free HTML page. The supervisor matches hashes of the final URL and HTML, view settings, policies and resource responses. Each tab runs its own scripts and can reuse the layout only if startup leaves the DOM unchanged. The same cache entry can identify elements with repeated styles. The renderer checks the parent style, matched rules and relevant attributes before copying a computed value from an earlier element in its own document. The receiving renderer binds the layout to its own document, fonts, links and images and paints its own tiles. Private tabs, form submissions, `no-store` documents and unsupported layouts such as fixed layers use the ordinary rendering path. The Performance panel shows **Shared layout cache · hit** under Rendering. Layout time includes transfer and reconstruction.

Opening a link or entering an address still checks the document through the HTTP cache. The tab can reuse a cached rendering when the final URL, document bytes, response policies, cookies and view settings match. The tab checks stale stylesheets with the server and compares the returned CSS, using validators when available. Other assets must still be fresh and unchanged. The app resets native form controls to their original defaults. A direct visit cannot take over an idle renderer with scripts, unfinished loads or changed interaction state. A direct visit gets a new history entry and starts at the top or the requested fragment.

Use Privacy → Clear Cookies to remove saved and in-memory cookies. Turning off Allow Cookies also clears them. Clear Browsing Data additionally removes saved windows, history, Back and Forward entries and the HTTP cache. Open pages and favourites stay available. The CLI has no persistent browsing data.

### Local bug reports

Click the bug in the toolbar, choose **Help → Report a Bug…** or type `!bug`.

In packaged builds, **Copy Details** copies the Else version and build, macOS version and CPU architecture. **Open GitHub Issues** opens a blank issue in your default browser. Else saves no report and sends no details. GitHub issues are public, so leave out personal information.

In local development builds, you can write an optional note. Choose **Save Report** to save your selections immediately on this Mac. Nothing is uploaded. Clear Browsing Data leaves saved reports in place.

**Standard** reports include the note, app version, build, Git revision and local change flag when available, macOS version, architecture, app uptime and memory use, viewport, zoom, scale, JavaScript setting and renderer startup status. They use event types and relative timings for up to 200 recent events on this page. They omit addresses, element names, pointer coordinates, raw errors, console text and screenshots unless you put those details in your note.

**Detailed** selects all available details below except the screenshot. Uncheck anything you want to leave out.

- The page address. Remove sensitive parts such as query parameters or fragments.
- Interaction details for this page, including hosts, click positions and element names. Times are in milliseconds since the first event on the page. Private windows keep no interaction history.
- Up to the last 20,000 characters of the page console.
- The page error and up to the first 8 KiB of the latest nonempty renderer error output in this tab’s engine session. It may come from an earlier page.
- The visible page as an sRGB PNG without the monitor’s colour profile.

Review these details for private information before sharing either file.

Local development builds (`make run` and `make mac`) save reports in the checkout’s ignored `log/` directory. Continuous activity logging is off by default. Use `make run-log` to build and launch with logging enabled. This build writes `activity.log` as you browse outside private windows, even if you never save a report. It includes interaction details across pages and, while “Trace browser API access in Console” is on, console messages. With API tracing on, regular tabs also log HTTP status, protocol when available, media type, cache use, cookie counts and script activity. The last 32 redacted HTML and JavaScript excerpts rotate through `log/responses/`. Each comes from at most the first 128 KiB read for a document, frame, classic script or module. The log distinguishes the literal phrase “Access is temporarily restricted” in source from its presence in HTML text before scripts run. Snapshots mask arbitrary text, attribute values, script identifiers and data. They are diagnostic text files, unsuitable for replay. Selecting Standard does not change this developer log.

- Use `make run` to rebuild with logging off. Reopening the same app with `make open-mac` keeps its build setting. Existing log files are retained.
- Set `BUG_REPORTS` to an absolute path for developer reports or use `BUG_REPORTS=` to try the public dialog.
- `make package-mac` defaults to the public dialog with continuous logging off.

### Downloads

Opening a PDF, office document, image, archive or HTTP attachment in the Mac app saves it to Downloads. Embedded images still render in the page. The status bar reports the result and the tab keeps its current page. Repeated names get a number before the extension.

Go streams the original navigation response over the engine pipe, so redirects, cookies and form submissions use the same request. The page body limit does not apply. The navigation timeout still applies. Swift chooses the destination, writes a temporary file and publishes it only after the complete response arrives.

### App Sandbox

`make mac`, `make run-mac` and `make package-mac` enable App Sandbox by default. The Swift app owns Downloads and browser storage. A bundled Swift XPC service has a separate container and outbound network access. It starts one Go supervisor for the app and returns separate command, event and control endpoints for each tab. The supervisor inherits the service sandbox, which has no Downloads entitlement or shared app container. It retains access to the service container and system files allowed by macOS. If the service fails, the app cannot launch Go directly.

Signing targets require an explicit `MAC_IDENTITY`. Run `security find-identity -v -p codesigning` and export the SHA-1 hash of your Apple Development identity in the build shell or its profile with `export MAC_IDENTITY="<40-digit hex hash>"`. Run `make run` to rebuild and launch. Use `make open-mac` to relaunch an existing build without a signing identity.

The build rejects an unset or blank identity and `MAC_IDENTITY=-`. If Else reports a signing problem, quit it and rebuild with your Apple Development identity.

App Sandbox stays enabled with [JavaScript](javascript.md#javascript-on-macos). Earlier unsandboxed profiles stay in place. Favourites, history, sessions and cookie files are not imported automatically. App Sandbox may hide the helper's CPU and memory counters in the Performance panel.

Run `make test-supervised` to exercise the default process model. For supervised window and storage checks, run `make test-mac-sandbox` in a logged-in Terminal. The hidden test app has its own bundle identifier and a separately signed test helper. Shells that deny access to `com.apple.secinitd` cannot initialize App Sandbox. The test target reports this before launch and exits with an error. The smoke test checks that the app cannot read the checkout's README. It creates temporary files in Downloads and the app container and checks that a signed test child of the XPC service is denied both read and write access. It also reopens a synthetic bookmark and checks helper recovery offline. Use `make smoke-mac-sandbox` to build and check the signatures alone.

### Video previews

In the tiled macOS app, Else automatically loads a still frame when a video first enters the viewport. Supplied posters and fallback images take priority. Else paints the page before requesting visible clips and shares downloads between videos with the same source.

For a preview, Else can fetch complete MP4 and QuickTime files up to 8 MiB each, using the page’s remaining resource budget and a five-second deadline for the batch. It skips unsupported sources, embedded documents and failed decodes. After decoding, the frame’s aspect ratio determines automatic dimensions. Explicit CSS sizes, aspect ratios and object fitting still apply.

### Optional macOS image decoding

The supervised macOS browser advertises the built-in image types and the bundled helper’s AVIF, JPEG XL, HEIC, GIF, BMP, ICO and TIFF support in the HTTP `Accept` header. Sending the header requires no decoder checks. An eligible `<picture>` source or a response needing an optional decoder triggers a check of the helper’s formats using small red test images. The supervisor caches the results for the tab. Only passing formats qualify for source selection and native decoding. The CLI uses the built-in formats.

The supervisor also uses the helper for cacheable full-size JPEG, PNG and WebP images so it can retain the pixels across renderer processes. The renderer can still decode the original bytes if the helper declines.

For JPEGs over 8 million pixels that fit the image limits, the Mac helper can decode at half, quarter or eighth resolution before resizing to the window. This saves decoding work and keeps the original dimensions for layout. The download size stays the same. Go decodes the original bytes when the picture needs EXIF rotation or mirroring, when half resolution would be too small, or when the helper cannot produce the requested size.

The engine reuses one helper for still images and reads premultiplied sRGB RGBA over pipes. It passes compressed bytes and the remaining pixel budget. Only the first frame, icon or TIFF page is rendered. ICO accepts both `image/vnd.microsoft.icon` and `image/x-icon`. Cancellation, a five-second timeout or a broken reply discards the worker. The next decode can start a fresh one. Video previews use separate short-lived invocations of the same executable.

In the macOS app, press ⌥⌘I and choose **Media** in the Developer Panel. The tab engine reports its own cached image checks and the current page’s video preview counts. Each image probe must return all 4,096 opaque red pixels. A transparent centre pixel on an image declared opaque causes the helper to reject that draw. Images with alpha can still be transparent.

To investigate a failure, start this filter in Terminal before opening a fresh tab. The helper reports empty opaque image draws and native video error codes without logging page URLs or file paths.

```sh
/usr/bin/log stream --style compact --predicate 'subsystem == "com.elsebrowser.Else" AND category == "ElseMedia"'
```

The panel works even when the current shell cannot read the macOS log. A probe launched from a restricted shell can give different results from the signed app launched in Finder.

Run `make test-media` to see which native formats pass on this Mac and exercise source selection, pixel limits and decoding on a loopback page.

Run `make test-media-sandbox` in a logged-in macOS Terminal to compare the same helper with and without the engine service’s App Sandbox profile. Each fixture should produce 4,096 opaque red pixels. A failure only in the sandboxed copy points to the profile. A failure in both copies can also come from restrictions inherited from the launching process. The test stops before launching if the session denies access to `secinitd`.

### Local video frame tests

On macOS 26 or later, `make test-video` runs the signed supervisor suite. A local fixture generator creates a two-frame Motion JPEG movie. The loopback page checks shared downloads, decoded tile pixels and the scroll offset at which an offscreen video starts loading. The app uses its normal XPC services and the supervisor supplies the movie bytes to the media worker.
