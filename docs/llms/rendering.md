# Rendering and resource limits

## Supported feature profile

Else Browser targets document-oriented sites. The CLI and macOS app share the same Go engine. This table describes the default builds.

| Area | Current support | Main limits |
| --- | --- | --- |
| Network | HTTP/1.1 and HTTP/2 over HTTPS, redirects, gzip, deflate and Brotli | TLS 1.3 or newer, explicit loopback HTTP for development, three redirects, 64 KiB response headers |
| Documents | UTF-8 HTML and plain text, links, lists, quotes, tables, code and images | 10 MiB decoded response body, 100,000 HTML markup tokens, 100,000 DOM nodes, 256 levels of elements, 10,000 visible links |
| Output | Terminal text with numbered links, full-page PNG, native macOS window with tiled rendering | Terminal output up to 1 MiB, PNG output up to 32 megapixels |
| CSS | Inline, embedded and linked sheets, cascade, custom properties, viewport and container width queries, combinators, `:is()`, `:where()`, `:not()` and `:has()` | A subset of block, inline, table, Flexbox, Grid and positioned layout |
| Graphics | PNG, JPEG, static WebP, SVG and optional macOS image formats, bundled and system fonts, TTF, OTF, WOFF and WOFF2 web fonts | Primarily Latin text. No video or audio playback |
| Interaction | Native tabs, windows, zoom, selection, find, favourites, history, optional session restoration and developer tools | The supervised Mac app runs page scripts by default. The CLI requires a separate worker and `-js` |
| Forms | Native inputs, file uploads, single and multiple selection, textareas, submit and reset buttons, constraint validation | Same-origin GET and POST. 100 MiB total files per submission, 4 MiB JSON command limit |
| Storage | Native cookie preferences, encrypted persistent cookies and a per-tab memory cache | Session cookies stay in their tab. Private windows use isolated per-tab cookies. The CLI keeps no persistent profile |

See [Render a page](#render-a-page) for the graphical subset and [Forms and browsing data](macos.md#forms-and-browsing-data) for storage and navigation rules.

## Resource limits

Graphical loads share a 30-second deadline, 200 requests and 64 MiB of response bodies per page, including delayed resources. Limits apply after HTTP decompression. The browser rejects oversized declared lengths before reading the body and checks streamed responses as it reads.

| Asset | Per file | Additional limits |
| --- | --- | --- |
| Linked CSS | 1 MiB | 2 MiB of CSS input for the cascade |
| PNG, JPEG, WebP and native still images | 10 MiB, or 4 MiB if the server gives no length | 8,192 pixels per side, 8 million pixels per image. Images of up to 32 million are shrunk to the width of the window |
| Static SVG | 1 MiB including inline SVG | 4,096 pixels per raster side, 8 million pixels per image |
| Web fonts | 2 MiB downloaded, 8 MiB decoded | Up to eight source files and 16 MiB of decoded font data per page |

The Mac app asks before it saves a file to the Downloads folder, showing the name, the site and the size the server declared. Nothing is read of the file until the user agrees, and the browser then requests it again. A download may be up to 512 MiB, counted after HTTP decompression.

Images share a 48-million-pixel page budget. Else Browser checks PNG, JPEG and WebP headers while downloading and SVG canvas dimensions before rasterisation. The macOS helper checks native image dimensions after the bounded download and before decoding. The engine checks them again before allocating pixels. Oversized resources are skipped. These budgets cover data and pixel counts, and process memory also includes decoder buffers, layout and rendering.

## Render a page

```sh
bin/else-browser --png page.png --width 800 example.com
bin/else-browser --png retina.png --width 390 --scale 2 example.com
bin/else-browser --png zoom.png --width 926 --zoom 1.25 news.ycombinator.com
```

The width controls wrapping in CSS pixels. Zoom sets the output magnification and rounds font metrics at that zoom. Scale changes the pixel density of the same layout. The PNG includes the full document height, up to 32 megapixels. Without `--png`, the CLI still prints text.

PNG output applies embedded, inline and linked CSS. It supports basic selectors, text styling, normal flow, positive margins, padding, solid borders, backgrounds and images in PNG, JPEG and static WebP formats.

Responsive images support `srcset` width and density descriptors on `<img>` and ordered `<picture>` sources. Selection uses supported image types, media conditions, `sizes`, zoom and display scale. Lazy images can use an explicit width attribute for `sizes="auto"`. Otherwise selection continues through the remaining sizes and defaults to `100vw`. The native engine reselects images on resize and scale changes, reusing the page cache and resource budgets.

The HTML parser collects resource links alongside images. The supervisor runs up to 12 transfers concurrently within the page budget, with at most six connections per public host. It can return a requested resource while other transfers continue. The renderer applies stylesheets in document order. Up to three workers decode eligible raster images after the renderer reserves pixels in document order. A fresh renderer can also decode up to three prefetched WOFF2 fonts in parallel. It selects faces in CSS order.

On an initial tiled navigation, the native app paints a preview before fetching ordinary external images. Explicitly high-priority images and image preloads can load with the preview. Long tables that repeat small icons and spacers can load up to three same-origin image URLs in the first pass to avoid a second layout. When images are deferred, a second layout adds them and updates their intrinsic sizes. Distant images with known dimensions can still wait until scrolling brings them near the viewport.

The app can have four tiles in flight. The Go supervisor sends a table of scroll speeds, row counts and memory budgets with each layout. The app samples movement and uses the matching entry without a round trip. It requests visible tiles first, then warms one viewport of rows in the direction of travel, initially downwards, increasing to 2.5 viewports during fast scrolling when memory allows. The supervisor prioritises requests, forwards cancellations and validates each reply against the current layout and expected pixel bounds. Two painters in the restricted renderer read the same display list with private caches. The supervisor reserves at most 16 MiB for tile payloads through the final write to the app. Document changes wait for outstanding tiles to drain.

Adjacent positive block margins use the larger gap. Selectors include attribute presence and exact equality. The responsive subset includes screen width queries, custom properties, viewport widths, sizing functions and basic Flexbox rows, columns, gaps, wrapping and shrinkage. The `flex-flow` shorthand supports row and column directions with wrap or nowrap. Rules inside `@layer` blocks apply in source order. Explicit layer priority is still unsupported. The engine also supports a first subset of these features.

- Tables share column widths across rows, wrap cell text and support simple row and column spans. A CSS table with direct cell children can form a single row. Tables support two-axis border spacing. Collapsed borders resolve each shared segment across cells, rows, columns, their groups and the table. Hidden edges suppress competing lines. Wider borders win, then style, source and the upper or left edge break ties.
- Relative, absolute and fixed block positions move paint and link rectangles together. Physical and logical inset shorthands use horizontal, left-to-right writing mode. Fixed boxes use the full-page origin in PNG output. The native tiled view supports multiple top-sticky blocks in normal flow alongside fixed controls. A single sticky foreground can move without repainting. Separate, non-overlapping bars that stay pinned through the document end can move independently using slices of a shared foreground. Bars with overflowing paint, controls or early release use updated snapshots during motion, reusing unchanged document tiles. A group of fixed backgrounds directly above an opaque canvas can stay in a separate viewport layer behind the scrolling tiles. Mixed scrolling and fixed backgrounds or intervening content still use viewport snapshots. Nested sticky and independently scrolling containers remain unsupported. Nested stacking contexts support a subset of CSS paint order.
- Grid supports signed and named lines, spans, row and column flow with dense placement, track alignment, intrinsic tracks, gaps, fixed and fractional widths, numeric repeat and basic minmax. Implicit rows and columns repeat sizing patterns. Column lists can combine fixed tracks with an `auto-fill` or `auto-fit` group. Empty auto-fit tracks collapse after placement. Intrinsic columns account for spanning items and support `fit-content()`. Fractional rows and columns redistribute space when tracks reach their minimum size. Flex items support ordering, partial growth and shrinkage, cross-axis alignment and distribution of wrapped lines with `align-content`. Block sizing includes intrinsic widths, aspect ratios and logical sizes in horizontal writing mode.
- CSS backgrounds support multi-stop linear gradients with percentage stops, degree angles or a single direction such as `to right`. Images and gradients can be interleaved in a list. Each layer can specify size, position, origin, clipping box and repetition on either axis. Shorter property lists cycle. Repeated tiles preserve their phase across regional paints. Backgrounds support isolated blend modes and fixed attachment. Fixed layers use the viewport in tiled mode and the full canvas in PNG exports.
- CSS icons can use a URL mask over a solid background colour, including a percent-encoded SVG embedded in the stylesheet.
- Static inline and external SVG support shapes, paths including arcs, lines, translated shapes, rotated rectangles, solid fills and a subset of linear gradients, masks, clipping and drop shadows. Scripts and external SVG references are unsupported.
- Public HTTPS documents may load images and stylesheets from public HTTPS origins for display, subject to Cross-Origin-Resource-Policy. Cross-origin fonts require anonymous CORS permission (one Access-Control-Allow-Origin value matching the requesting origin or `*`). Each hop is checked. Foreign requests neither send nor store cookies. Local documents only load same-origin resources. `@font-face` sources support TrueType, OpenType, WOFF and WOFF2 served as `font/ttf`, `font/otf`, `font/woff` and `font/woff2`. For generic octet-stream font responses, Else checks the file signature before decoding. Variable faces use numeric CSS weights, declared weight ranges and explicit `font-variation-settings`. Failed sources fall through to the next URL or a bundled font. Font loading prioritises requested weights before trying substitutions within the page budget. Page text uses per-rune glyph lookup. Else ignores OpenType GSUB substitutions and Apple morx ligatures, including features requested through CSS. Kerning, positioning and variation axes still apply. Fonts containing these tables remain usable. `@font-face` rules can also hold the font in a `data:` address, scale it and replace its line metrics. Small capitals, raised letters, bold and slanted text are drawn from the upright face when a font has none, unless `font-synthesis` turns this off. On macOS, missing arrows and keyboard symbols use Apple Symbols, with Arial Unicode as a second choice. Missing CJK glyphs use Arial Unicode. Installed fallback fonts load on demand and share their font data across sizes.
- Each font defaults to 2 MiB downloaded (`client.MaxFontBytes`) and 8 MiB decoded (`graphics.MaxDecodedFontBytes`). The decoder checks the WOFF2 header, table sizes and metadata before expansion and checks the resulting font data again. These limits do not cap process memory.
- Each native tab retains up to 32 decoded web fonts or 16 MiB of decoded font data, whichever comes first. Reuse requires the same top-level origin, media type and font bytes after the normal resource checks. Hits still count against the new page's font budget. Clearing the cache or trimming memory releases the cache's references. Active pages keep their own font references.

### Named font fallbacks

Else matches named families and known aliases such as `OpenSans`, `Open Sans Web` and `InterVariable` to bundled fonts. Else also checks explicitly supported system families such as `HelveticaNeue` on macOS. A leading `local()` source can name a recognised face under a custom CSS family. Else preserves the rule’s descriptors and skips the download when the style and weight are available locally. Font preload hints wait for CSS matching. A limited subset or an explicit `unicode-range` can still require a download for missing characters. Complete families use normal glyph fallback for other scripts.

For `sans-serif`, Else uses Helvetica when available and Inter otherwise. For `serif`, it uses Times when available and Tinos otherwise. An explicit missing family still falls through to the next name in the CSS list. Source Sans Pro and Source Sans Pro Web resolve to Source Sans 3. Inter, Open Sans, Roboto, Source Sans 3, Source Code Pro, Lora and Libre Baskerville include true italics. The other bundled families use the usual CSS rules for synthesising a slant.

| Family | Bundled source | SIL Open Font License 1.1 |
| --- | --- | --- |
| Raleway | [Complete variable TTF](https://github.com/google/fonts/tree/1a41ab4a2620e1e082502f8b884d05ab88d5aba3/ofl/raleway), stored with lossless gzip compression | [Raleway](../licenses/LICENSE-Raleway) |
| Source Code Pro | [Adobe 1.026 upright and italic variable WOFF2 fonts](https://github.com/adobe-fonts/source-code-pro/tree/d3f1a5962cde503f9409c21e58527611d4a19ef1/WOFF2/VF), weights 200–900 | [Source Code Pro](../licenses/LICENSE-SourceCodePro) |
| Source Sans 3 | [Adobe 3.052 upright and italic variable WOFF2 fonts](https://github.com/adobe-fonts/source-sans/tree/3.052R/WOFF2/VF), weights 200–900 | [Source Sans 3](../licenses/LICENSE-SourceSans3) |
| Open Sans | [Complete upright and italic variable fonts](https://github.com/google/fonts/tree/8b0a1d0f5983c89bc2b93f1b5fb55f9e252744b5/ofl/opensans), converted to WOFF2 without subsetting, weights 300–800 and widths 75–100% | [Open Sans](../licenses/LICENSE-OpenSans) |
| Roboto | [Complete upright and italic variable fonts](https://github.com/google/fonts/tree/1c627bfa375fc51cf86fabeca4f6e08a95f0aa5c/ofl/roboto), converted to WOFF2 without subsetting, weights 100–900 and widths 75–100% | [Roboto](../licenses/LICENSE-Roboto) |
| Lora | [Complete upright and italic variable fonts](https://github.com/google/fonts/tree/169b5d65c6764a0faf1a1753f187c64d5b8ab44f/ofl/lora), WOFF2 without table transforms, weights 400–700 | [Lora](../licenses/LICENSE-Lora) |
| Libre Baskerville | [Complete upright and italic variable fonts](https://github.com/google/fonts/tree/b3d4b3ba7c4d54f15ed2be72d7f58b9097c3b252/ofl/librebaskerville), WOFF2 without table transforms, weights 400–700 | [Libre Baskerville](../licenses/LICENSE-LibreBaskerville) |
| Oswald | [Complete upright variable font](https://github.com/google/fonts/tree/8b0a1d0f5983c89bc2b93f1b5fb55f9e252744b5/ofl/oswald), WOFF2, weights 200–700 | [Oswald](../licenses/LICENSE-Oswald) |
| Bebas Neue | [Complete regular font](https://github.com/google/fonts/tree/61bd3691179a5eff6285ffe40b4bb94d8f174252/ofl/bebasneue), WOFF2 | [Bebas Neue](../licenses/LICENSE-BebasNeue) |
| Abril Fatface | [Complete regular TTF](https://github.com/google/fonts/tree/f60b457bc90062c17f9bf80a882da25a86f56200/ofl/abrilfatface), stored with lossless gzip compression | [Abril Fatface](../licenses/LICENSE-AbrilFatface) |
| Inter | [Complete upright and italic variable WOFF2 fonts](https://github.com/rsms/inter/tree/v4.1/docs/font-files), weights 100–900 and optical sizes 14–32 | [Inter](../licenses/LICENSE-Inter) |
| Tinos | Fontsource 6.0.2, Latin WOFF2 [regular](https://cdn.jsdelivr.net/npm/@fontsource/tinos@6.0.2/files/tinos-latin-400-normal.woff2) and [bold](https://cdn.jsdelivr.net/npm/@fontsource/tinos@6.0.2/files/tinos-latin-700-normal.woff2) | [Tinos](../licenses/LICENSE-Tinos) |
| Atkinson Hyperlegible | Fontsource 6.0.0, Latin WOFF2 [regular](https://cdn.jsdelivr.net/npm/@fontsource/atkinson-hyperlegible@6.0.0/files/atkinson-hyperlegible-latin-400-normal.woff2) and [bold](https://cdn.jsdelivr.net/npm/@fontsource/atkinson-hyperlegible@6.0.0/files/atkinson-hyperlegible-latin-700-normal.woff2) | [Atkinson Hyperlegible](../licenses/LICENSE-AtkinsonHyperlegible) |

The app includes these notices in its resources. Keep the licence files alongside the CLI when distributing it.

Offline tests serve the original Raleway Latin WOFF2 from [Ghost Linux](https://ghostlinux.dev/assets/raleway-latin.woff2) under the [SIL Open Font License](../../internal/render/graphics/testdata/OFL.txt).

Run `make wpt` for the [offline reference tests](../../test/wpt/README.md).

Only graphical preparation requests stylesheets, images and web fonts. Automatic loads use HTTPS for public destinations and stay on the same origin for loopback pages. A failed stylesheet is skipped and a missing image uses its alt text. Changing the width or scale of a prepared page requires no further requests.
