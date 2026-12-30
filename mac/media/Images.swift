import Foundation
import ImageIO

// One request at a time. All integers are unsigned 32-bit big endian.
// Request: format ID, encoded length, remaining pixels, width of the window,
// encoded bytes.
// Reply: width and height of the picture, width and height of its pixels, then
// tightly packed premultiplied sRGB RGBA. A large picture is shrunk to the
// window. One over the limits has its size, but no pixels.
// A zero width has no payload. Height 0 means rejection, 1 means an
// opaque source failed to draw. Neither invalidates the next request.
private let imageTypes = [
    "public.avif", "public.jpeg-xl", "public.heic", "com.compuserve.gif",
    "com.microsoft.bmp", "com.microsoft.ico", "public.tiff",
    // The renderer can decode these formats itself. Keep them after the probes.
    "public.jpeg", "public.png", "org.webmproject.webp"
]

private let maxImageBytes = 10 * 1024 * 1024

private enum ImageFailure: Error { case emptyDraw }

private enum Raster { case drawn(CGContext, Int, Int), oversize(Int, Int) }

// Decode at the coarsest JPEG scale that still covers the requested pixels.
// Some sources ignore the subsampling option. Let Go handle those instead.
private func scaledJPEG(_ source: CGImageSource, from w: Int, _ h: Int, to width: Int, _ height: Int) -> CGImage? {
    guard let factor = [8, 4, 2].first(where: { w / $0 >= width && h / $0 >= height }) else { return nil }
    let options: [CFString: Any] = [
        kCGImageSourceSubsampleFactor: factor,
        kCGImageSourceShouldCacheImmediately: true
    ]
    guard let image = CGImageSourceCreateImageAtIndex(source, 0, options as CFDictionary),
          (w / factor...(w + factor - 1) / factor).contains(image.width),
          (h / factor...(h + factor - 1) / factor).contains(image.height) else { return nil }
    return image
}

private func raster(_ data: Data, type: String, pixels: Int, window: Int) throws -> Raster? {
    guard let source = CGImageSourceCreateWithData(data as CFData, nil),
          let found = CGImageSourceGetType(source) as String?,
          // An AVIF or HEIC picture may give only the brand that they share.
          found == type || found == "public.heif" && (type == "public.avif" || type == "public.heic"),
          CGImageSourceGetStatus(source) == .statusComplete,
          let props = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
          let w = props[kCGImagePropertyPixelWidth] as? Int, (1...65535).contains(w),
          let h = props[kCGImagePropertyPixelHeight] as? Int, (1...65535).contains(h) else { return nil }
    // Orientations from 5 lie on their side.
    let turned = (props[kCGImagePropertyOrientation] as? Int ?? 1) >= 5
    let width = turned ? h : w, height = turned ? w : h
    let shrinks = w*h > 8_000_000
    var keptWidth = width, keptHeight = height
    if shrinks {
        let scale = min(1, Double(window) / Double(width), (8_000_000 / Double(w*h)).squareRoot())
        keptWidth = Int(Double(width) * scale)
        keptHeight = Int(Double(height) * scale)
    }
    guard max(w, h) <= 8192, w*h <= 32_000_000, keptWidth > 0, keptHeight > 0,
          keptWidth*keptHeight <= pixels else { return .oversize(width, height) }

    let image: CGImage
    if type == "public.jpeg" || type == "public.png" || type == "org.webmproject.webp" {
        guard (props[kCGImagePropertyOrientation] as? Int ?? 1) == 1 else { return nil }
        if shrinks {
            guard type == "public.jpeg",
                  let scaled = scaledJPEG(source, from: w, h, to: keptWidth, keptHeight) else { return nil }
            image = scaled
        } else {
            guard let full = CGImageSourceCreateImageAtIndex(source, 0, nil),
                  full.width == w, full.height == h else { return nil }
            image = full
        }
    } else {
        // Use the primary still or first animation frame, applying EXIF orientation.
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceThumbnailMaxPixelSize: max(keptWidth, keptHeight),
            kCGImageSourceShouldCacheImmediately: true
        ]
        guard let thumbnail = CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary),
              // ImageIO rounds the shorter side of a smaller picture.
              shrinks ? abs(thumbnail.width - keptWidth) < 3 && abs(thumbnail.height - keptHeight) < 3 :
                  (thumbnail.width == w && thumbnail.height == h) || (thumbnail.width == h && thumbnail.height == w)
        else { return nil }
        image = thumbnail
    }
    guard let space = CGColorSpace(name: CGColorSpace.sRGB),
          let ctx = CGContext(data: nil, width: shrinks ? keptWidth : image.width,
                              height: shrinks ? keptHeight : image.height,
                              bitsPerComponent: 8, bytesPerRow: (shrinks ? keptWidth : image.width)*4, space: space,
                              bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return nil }
    if type == "public.jpeg" { ctx.interpolationQuality = .high }
    ctx.draw(image, in: CGRect(x: 0, y: 0, width: ctx.width, height: ctx.height))
    // An opaque source must paint the centre pixel. A clear canvas can
    // otherwise look like a successful draw after a deferred codec failure.
    if [.none, .noneSkipFirst, .noneSkipLast].contains(image.alphaInfo),
       let bytes = ctx.data?.assumingMemoryBound(to: UInt8.self),
       bytes[(ctx.height / 2) * ctx.bytesPerRow + (ctx.width / 2) * 4 + 3] == 0 {
        mediaLog.error("ImageIO returned an opaque \(type, privacy: .public) image but drew no centre pixel")
        throw ImageFailure.emptyDraw
    }
    return shrinks ? .drawn(ctx, width, height) : .drawn(ctx, ctx.width, ctx.height)
}

func serveImages() throws {
    let input = FileHandle.standardInput, output = FileHandle.standardOutput
    while true {
        let header = input.readData(ofLength: 16)
        if header.isEmpty { return }
        guard header.count == 16 else { throw PreviewError.invalidInput }
        func field(_ offset: Int) -> Int {
            Int(header.withUnsafeBytes { $0.loadUnaligned(fromByteOffset: offset, as: UInt32.self).bigEndian })
        }
        let format = field(0), count = field(4), pixels = field(8), window = field(12)
        guard imageTypes.indices.contains(format), (1...maxImageBytes).contains(count) else {
            throw PreviewError.invalidInput
        }
        func reply(_ width: Int, _ height: Int, _ keptWidth: Int = 0, _ keptHeight: Int = 0) throws {
            let sizes = [width, height, keptWidth, keptHeight].map { UInt32($0).bigEndian }
            try sizes.withUnsafeBytes { try output.write(contentsOf: $0) }
        }
        try autoreleasepool {
            let data = input.readData(ofLength: count)
            guard data.count == count else { throw PreviewError.invalidInput }
            let result: Raster?
            do {
                result = try raster(data, type: imageTypes[format], pixels: pixels, window: window)
            } catch ImageFailure.emptyDraw {
                try reply(0, 1)
                return
            }
            if case let .oversize(w, h) = result {
                try reply(w, h)
                return
            }
            guard case let .drawn(ctx, w, h) = result, let ptr = ctx.data else {
                try reply(0, 0)
                return
            }
            try reply(w, h, ctx.width, ctx.height)
            try withExtendedLifetime(ctx) {
                try output.write(contentsOf: UnsafeRawBufferPointer(start: ptr, count: ctx.bytesPerRow*ctx.height))
            }
        }
    }
}
