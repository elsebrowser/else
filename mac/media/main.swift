// Supervised workers return pixels. The standalone file tool returns a PNG.
import AVFoundation
import ImageIO
import OSLog
import UniformTypeIdentifiers

let mediaLog = Logger(subsystem: "com.elsebrowser.Else", category: "ElseMedia")

let maxInputBytes = 4 * 1024 * 1024
let maxMovieBytes = 8 * 1024 * 1024

enum PreviewError: Error {
    case invalidInput, invalidDimensions, pngEncoding
}

// Motion JPEG tracks already contain complete images. Read a compressed
// sample without asking VideoToolbox to create a decoder session.
@available(macOS 26, *)
func jpegFrame(_ asset: AVAsset) async throws -> CGImage? {
    guard let track = try await asset.loadTracks(withMediaType: .video).first,
          try await track.load(.preferredTransform).isIdentity,
          let format = try await track.load(.formatDescriptions).first,
          format.mediaSubType.rawValue == kCMVideoCodecType_JPEG else { return nil }
    let reader = try AVAssetReader(asset: asset)
    let output = AVAssetReaderTrackOutput(track: track, outputSettings: nil)
    guard reader.canAdd(output) else { return nil }
    let provider = reader.outputProvider(for: output)
    try reader.start()
    defer { reader.cancelReading() }
    while let next = try await provider.next() {
        if next.withUnsafeSampleBuffer({ $0.numSamples == 0 }) { continue }
        return next.withUnsafeSampleBuffer { thumbnail($0) }
    }
    return nil
}

func thumbnail(_ sample: CMSampleBuffer) -> CGImage? {
    guard sample.numSamples == 1,
          let block = sample.dataBuffer, (1...maxInputBytes).contains(block.dataLength) else { return nil }
    var data = Data(count: block.dataLength)
    let status = data.withUnsafeMutableBytes { bytes in
        CMBlockBufferCopyDataBytes(block, atOffset: 0, dataLength: bytes.count, destination: bytes.baseAddress!)
    }
    guard status == noErr, let source = CGImageSourceCreateWithData(data as CFData, nil),
          CGImageSourceGetType(source) as String? == UTType.jpeg.identifier,
          let props = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
          let w = props[kCGImagePropertyPixelWidth] as? Int, w > 0,
          let h = props[kCGImagePropertyPixelHeight] as? Int, h > 0 else { return nil }
    let scale = min(1, 640 / Double(w), 360 / Double(h))
    let limit = max(1, Int(Double(max(w, h)) * scale))
    return CGImageSourceCreateThumbnailAtIndex(source, 0, [
        kCGImageSourceCreateThumbnailFromImageAlways: true,
        kCGImageSourceThumbnailMaxPixelSize: limit
    ] as CFDictionary)
}

func firstFrame(_ asset: AVAsset) async throws -> CGImage {
    if #available(macOS 26, *), let image = try? await jpegFrame(asset) { return image }
    let generator = AVAssetImageGenerator(asset: asset)
    generator.appliesPreferredTrackTransform = true
    generator.maximumSize = CGSize(width: 640, height: 360)
    return try await generator.image(at: .zero).image
}

func preview(_ url: URL) async throws -> CGImage {
    guard url.isFileURL else { throw PreviewError.invalidInput }
    let info = try url.resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey])
    guard info.isRegularFile == true,
          let bytes = info.fileSize, (1...maxMovieBytes).contains(bytes),
          ["mov", "mp4"].contains(url.pathExtension.lowercased()) else {
        throw PreviewError.invalidInput
    }
    let asset = AVURLAsset(url: url, options: [
        AVURLAssetReferenceRestrictionsKey: AVAssetReferenceRestrictions.forbidAll.rawValue
    ])
    let image = try await firstFrame(asset)
    guard (1...640).contains(image.width), (1...360).contains(image.height) else {
        throw PreviewError.invalidDimensions
    }
    return image
}

func png(_ image: CGImage) throws -> Data {
    let data = NSMutableData()
    guard let output = CGImageDestinationCreateWithData(data, UTType.png.identifier as CFString, 1, nil) else {
        throw PreviewError.pngEncoding
    }
    CGImageDestinationAddImage(output, image, nil)
    guard CGImageDestinationFinalize(output) else { throw PreviewError.pngEncoding }
    return data as Data
}

#if SMOKE_TEST
guard outboundDenied() else { exit(3) }
#endif

if CommandLine.arguments.count == 2, CommandLine.arguments[1] == "--images" {
    do { try serveImages() } catch { exit(1) }
    exit(0)
}

guard CommandLine.arguments.count == 2 else {
    FileHandle.standardError.write(Data("Expected one local MP4 or MOV path\n".utf8))
    exit(2)
}
// A supervised helper has its own sandbox. Only it can read its temporary movie.
func pipedPreview() async throws -> Data {
    let input = FileHandle.standardInput
    var data = Data()
    while let chunk = try input.read(upToCount: 65536), !chunk.isEmpty {
        guard data.count + chunk.count <= maxMovieBytes else { throw PreviewError.invalidInput }
        data.append(chunk)
    }
    guard data.count >= 16, data[4..<8].elementsEqual("ftyp".utf8) else {
        throw PreviewError.invalidInput
    }
    let ext = data[8..<12].elementsEqual("qt  ".utf8) ? "mov" : "mp4"
    let movie = try MovieScratch(data, ext: ext)
    defer { withExtendedLifetime(movie) {} }
    let image = try await preview(movie.url)
    let width = image.width, height = image.height
    guard let space = CGColorSpace(name: CGColorSpace.sRGB),
          let context = CGContext(data: nil, width: width, height: height, bitsPerComponent: 8,
                                  bytesPerRow: width * 4, space: space,
                                  bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue),
          let pixels = context.data else { throw PreviewError.invalidDimensions }
    context.draw(image, in: CGRect(x: 0, y: 0, width: width, height: height))
    var result = [UInt32(width).bigEndian, UInt32(height).bigEndian].withUnsafeBytes { Data($0) }
    result.append(pixels.assumingMemoryBound(to: UInt8.self), count: width * height * 4)
    return result
}

do {
    let frame: Data
    if CommandLine.arguments[1] == "--movie" {
        frame = try await pipedPreview()
    } else {
        frame = try png(await preview(URL(fileURLWithPath: CommandLine.arguments[1])))
    }
    try FileHandle.standardOutput.write(contentsOf: frame)
} catch {
    let failure = error as NSError
    mediaLog.error("Video preview failed. Domain \(failure.domain, privacy: .public), code \(failure.code)")
    if let cause = failure.userInfo[NSUnderlyingErrorKey] as? NSError {
        mediaLog.error("Underlying failure. Domain \(cause.domain, privacy: .public), code \(cause.code)")
    }
    FileHandle.standardError.write(Data("Preview failed: \(error)\n".utf8))
    exit(1)
}
