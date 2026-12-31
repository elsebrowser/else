import AppKit

@MainActor
struct RenderViewport {
    let width: Int
    let height: Int
    let top: Int
    let scale: Int
    let view: PageView?
    let pixelsOnly: Bool
}

extension Browser {
    func renderViewport(retryingLayout: Bool) -> RenderViewport? {
        let width = Int(ceil(scroll.contentSize.width / zoom))
        guard width > 0 else { return nil }
        let top = displayed == generation ? max(0, Int(scroll.documentVisibleRect.minY)) : 0
        let view = scroll.documentView as? PageView
        let viewport = max(1, Int(ceil(scroll.contentSize.height / zoom)))
        let pixelsOnly =
            !motion.refreshing && view?.offsetPending != true && !resourcesPending && !retryingLayout && displayed == generation && view != nil && displayedZoom == zoom
            && view?.frame.width == scroll.contentSize.width
            && (!tiled || (view?.tiles?.layoutInfo.width == width && (view?.tiles?.layoutInfo.viewport ?? viewport) == viewport))
        let scale = Int(window.backingScaleFactor)
        return RenderViewport(width: width, height: viewport, top: top, scale: scale, view: view, pixelsOnly: pixelsOnly)
    }

    func renderRequest(for viewport: RenderViewport) -> Request {
        let view = viewport.view
        // Only Go knows the destination of a history traversal.
        let traversal = action == "back" || action == "forward"
        return Request(
            cookieOptOut: owner?.cookieOptOut, cookiePause: cookiePause,
            motion: tiled ? true : nil, reducedMotion: tiled && Browser.reducedMotion ? true : nil,
            previewVideos: resourcesPending ? true : nil,
            preferredFormat: displayed != generation && format == nil ? navigation.preferredFormat : nil,
            format: format, readerAI: navigation.readerAI ? true : nil, scrolled: displayed == generation && view?.offsets.isEmpty == false ? view?.offsets : nil,
            action: tiled ? action : nil, geometry: tiled ? "binary-v2" : nil,
            scheduling: tiled ? TileLayout.scheduling : nil, native: true, fixedLayers: tiled ? true : nil, stickyLayers: tiled ? true : nil,
            stickyBands: tiled ? true : nil, backdropLayers: tiled ? true : nil,
            staged: tiled ? true : nil,
            rss: displayed != generation && (traversal || currentURL == "about:rss") ? rssPage() : nil,
            history: displayed != generation && (traversal || currentURL == "about:history") ? libraryPage(history: true) : nil,
            favourites: displayed != generation && (traversal || currentURL == "about:favourites") ? libraryPage(history: false) : nil,
            settings: displayed != generation && (traversal || currentURL == "about:settings") ? pageSettings : nil,
            readerCSS: displayed != generation && (traversal || currentURL != "about:settings") ? owner?.readerCSS : nil,
            webStyles: displayed != generation && (traversal || !currentURL.hasPrefix("about:")) ? owner?.webStyles : nil,
            trustedFontsOnly: owner?.trustedFontsOnly,
            disableDomainBlocking: displayed != generation || resourcesPending ? owner?.disableDomainBlocking : nil,
            disableCrossSiteBlocking: displayed != generation || resourcesPending ? owner?.disableCrossSiteBlocking : nil,
            initial: displayed != generation, pixelsOnly: viewport.pixelsOnly && displayedCookieOptOut == (owner?.cookieOptOut == true) && cookieOutcome != "hidden",
            previousTop: displayed == generation ? 0 : max(0, Int(scroll.documentVisibleRect.minY)), top: viewport.top,
            viewport: viewport.height, zoom: zoom,
            generation: generation, type: tiled ? "layout" : action, url: currentURL,
            width: viewport.width, scale: viewport.scale)
    }

    func replacementViewport(for layout: TileLayout, zoom: CGFloat, target: Int?) -> CGRect {
        let height = scroll.contentSize.height / zoom
        let offset = target.map { CGFloat($0) } ?? scroll.documentVisibleRect.minY
        let top = restoredTop(height: CGFloat(layout.height), viewport: height,
            fallback: min(max(0, offset), max(0, CGFloat(layout.height) - height)))
        return CGRect(x: 0, y: top, width: CGFloat(layout.width), height: height)
    }
}
