import AVFoundation
import ImageIO
import UniformTypeIdentifiers

enum Fixture {
    // Mux red then blue JPEGs without requiring a VideoToolbox encoder.
    @available(macOS 26, *)
    static func videoFixture() async throws -> Data {
        func check(_ status: OSStatus) { precondition(status == noErr, "OSStatus \(status)") }
        let files = FileManager.default
        let folder = files.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try files.createDirectory(at: folder, withIntermediateDirectories: false)
        defer { try? files.removeItem(at: folder) }
        let url = folder.appendingPathComponent("colors.mov")
        let width = 800, height = 480
        var format: CMVideoFormatDescription?
        check(CMVideoFormatDescriptionCreate(allocator: nil, codecType: kCMVideoCodecType_JPEG,
                                             width: Int32(width), height: Int32(height), extensions: nil, formatDescriptionOut: &format))
        let writer = try AVAssetWriter(outputURL: url, fileType: .mov)
        let input = AVAssetWriterInput(mediaType: .video, outputSettings: nil, sourceFormatHint: format)
        let receiver = writer.inputReceiver(for: input)
        try writer.start()
        writer.startSession(atSourceTime: .zero)
        for index in 0..<2 {
            let context = CGContext(data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: 0,
                                    space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)!
            context.setFillColor(red: index == 0 ? 1 : 0, green: 0, blue: index == 0 ? 0 : 1, alpha: 1)
            context.fill(CGRect(x: 0, y: 0, width: width, height: height))
            let data = NSMutableData()
            let destination = CGImageDestinationCreateWithData(data, UTType.jpeg.identifier as CFString, 1, nil)!
            CGImageDestinationAddImage(destination, context.makeImage()!, nil)
            precondition(CGImageDestinationFinalize(destination))
            var block: CMBlockBuffer?
            check(CMBlockBufferCreateWithMemoryBlock(allocator: nil, memoryBlock: nil, blockLength: data.length,
                blockAllocator: nil, customBlockSource: nil, offsetToData: 0, dataLength: data.length, flags: 0, blockBufferOut: &block))
            check(CMBlockBufferReplaceDataBytes(with: data.bytes, blockBuffer: block!, offsetIntoDestination: 0, dataLength: data.length))
            var timing = CMSampleTimingInfo(duration: CMTime(value: 1, timescale: 2), presentationTimeStamp: CMTime(value: Int64(index), timescale: 2), decodeTimeStamp: .invalid)
            var size = data.length
            var sample: CMSampleBuffer?
            check(CMSampleBufferCreateReady(allocator: nil, dataBuffer: block, formatDescription: format, sampleCount: 1,
                sampleTimingEntryCount: 1, sampleTimingArray: &timing, sampleSizeEntryCount: 1, sampleSizeArray: &size, sampleBufferOut: &sample))
            try await receiver.append(CMReadySampleBuffer(unsafeBuffer: sample!))
        }
        receiver.finish()
        await writer.finishWriting()
        guard writer.status == .completed else { throw writer.error ?? CocoaError(.fileWriteUnknown) }
        return try Data(contentsOf: url)
    }
}

guard #available(macOS 26, *), CommandLine.arguments.count == 2 else {
    throw CocoaError(.featureUnsupported)
}
try await Fixture.videoFixture().write(to: URL(fileURLWithPath: CommandLine.arguments[1]), options: .withoutOverwriting)
