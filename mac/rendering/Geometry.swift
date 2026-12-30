import Foundation

extension Run {
    // binary-v2 uses little-endian words. Unpadded UTF-8 strings can leave the
    // next record unaligned. Advances are indexed by UTF-16, as in PageText.
    static func decodeGeometry(_ payload: Data) throws -> (runs: [Run], links: [Run], cursors: [Run]) {
        try payload.withUnsafeBytes { (bytes: UnsafeRawBufferPointer) in
            var offset = 0
            func word() throws -> UInt32 {
                guard bytes.count - offset >= 4 else { throw CocoaError(.fileReadCorruptFile) }
                defer { offset += 4 }
                return UInt32(littleEndian: bytes.loadUnaligned(fromByteOffset: offset, as: UInt32.self))
            }
            func signed() throws -> Int { Int(Int32(bitPattern: try word())) }
            let runs = Int(try word()), links = Int(try word()), cursors = Int(try word())
            guard runs + links + cursors <= (bytes.count - offset) / 32 else { throw CocoaError(.fileReadCorruptFile) }
            func records(_ count: Int) throws -> [Run] {
                var result: [Run] = []
                result.reserveCapacity(count)
                for _ in 0..<count {
                    let start = try Point(X: signed(), Y: signed())
                    let end = try Point(X: signed(), Y: signed())
                    let group = Int(try word()), flags = try word(), length = Int(try word()), advances = Int(try word())
                    guard advances <= length, advances * 4 + length <= bytes.count - offset
                    else { throw CocoaError(.fileReadCorruptFile) }
                    let ends = try (0..<advances).map { _ in try signed() }
                    guard let text = String(bytes: bytes[offset..<(offset + length)], encoding: .utf8),
                        advances == 0 || advances == text.utf16.count
                    else { throw CocoaError(.fileReadCorruptFile) }
                    offset += length
                    result.append(Run(Bounds: Box(Min: start, Max: end), Text: text,
                        group: group == 0 ? nil : group, inert: flags & 1 != 0 ? true : nil,
                        paragraph: flags & 8 != 0 ? true : nil, joined: flags & 2 != 0 ? true : nil, rtl: flags & 4 != 0 ? true : nil, ends: ends.isEmpty ? nil : ends))
                }
                return result
            }
            let result = try (records(runs), records(links), records(cursors))
            guard offset == bytes.count else { throw CocoaError(.fileReadCorruptFile) }
            return result
        }
    }
}
