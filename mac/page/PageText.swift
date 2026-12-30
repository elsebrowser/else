import CoreGraphics
import Foundation

// Offsets use UTF-16 so that AppKit ranges and NSString searches agree.
struct PageText {
    struct Span {
        let run: Run
        let range: NSRange

        func boundary(_ index: Int) -> CGFloat {
            let (start, end) = run.rtl == true ? (run.rect.maxX, run.rect.minX) : (run.rect.minX, run.rect.maxX)
            if index <= 0 { return start }
            if index >= range.length { return end }
            return CGFloat(run.ends?[index - 1] ?? Int(end))
        }

        func highlight(_ selection: NSRange, after previous: Span? = nil) -> CGRect? {
            let first = max(range.location, selection.location)
            let last = min(NSMaxRange(range), NSMaxRange(selection))
            guard first <= last else { return nil }
            // Spaces inserted between words have a text offset but no glyph run.
            // Include one at the leading edge only when its offset is selected.
            var start = boundary(first - range.location)
            if let previous, selection.location < range.location, NSMaxRange(previous.range) + 1 == range.location,
               (previous.run.fixed == true) == (run.fixed == true),
               (previous.run.rtl == true) == (run.rtl == true),
               previous.run.rect.minY == run.rect.minY, previous.run.rect.maxY == run.rect.maxY {
                let edge = previous.boundary(previous.range.length)
                let gap = run.rtl == true ? edge - run.rect.maxX : run.rect.minX - edge
                // Don't paint across columns or overlapping runs.
                if gap > 0 && gap <= run.rect.height { start = edge }
            }
            let end = boundary(last - range.location)
            guard start != end else { return nil }
            return CGRect(x: min(start, end), y: run.rect.minY, width: abs(end - start), height: run.rect.height)
        }
    }

    let string: NSString
    let spans: [Span]
    // The parts that user-select: all selects together.
    private var wholes: [Int: NSRange] = [:]

    init(_ runs: [Run]) {
        var text = ""
        var result: [Span] = []
        var offset = 0
        for run in runs {
            if let last = result.last, run.joined != true {
                text += run.rect.minY > last.run.rect.maxY + 2 ? "\n" : " "
                offset += 1
            }
            let length = run.Text.utf16.count
            result.append(Span(run: run, range: NSRange(location: offset, length: length)))
            text += run.Text
            offset += length
        }
        string = text as NSString
        spans = result
        for span in result {
            if let group = span.run.group {
                wholes[group] = wholes[group].map { NSUnionRange($0, span.range) } ?? span.range
            }
        }
    }

    // Coalesce touching highlights on each line. The view fills the whole
    // selection in one operation, even when it spans several lines.
    func highlights(_ selection: NSRange, in dirty: CGRect, includingInert: Bool = false,
                    translation: (CGRect) -> CGFloat = { _ in 0 }) -> [CGRect] {
        var rects: [CGRect] = []
        var previous: Span?
        for span in spans {
            if span.range.location > NSMaxRange(selection) { break }
            if NSMaxRange(span.range) < selection.location { continue }
            if span.run.inert == true && !includingInert {
                previous = nil
                continue
            }
            defer { previous = span }
            let bounds = span.run.rect
            let dy = span.run.fixed == true ? translation(bounds) : 0
            guard bounds.maxY + dy > dirty.minY, bounds.minY + dy < dirty.maxY,
                  let highlight = span.highlight(selection, after: previous) else { continue }
            let rect = highlight.offsetBy(dx: 0, dy: dy)
            guard dirty.intersects(rect) else { continue }
            if let last = rects.last, last.minY == rect.minY, last.maxY == rect.maxY,
               last.maxX >= rect.minX, last.minX <= rect.maxX {
                rects[rects.count - 1] = last.union(rect)
            } else {
                rects.append(rect)
            }
        }
        return rects
    }

    // Returns a selection with the rest of anything that is selected as a whole.
    func widened(_ selection: NSRange) -> NSRange {
        guard selection.length > 0 else { return selection }
        return wholes.values.reduce(selection) {
            NSIntersectionRange($1, selection).length > 0 ? NSUnionRange($0, $1) : $0
        }
    }

    // Keep block breaks for counting, independent of the line gaps used for Copy.
    // Without a selection include all rendered text, even if selection is disabled.
    func forCounting(selection: NSRange?) -> String {
        var result = ""
        var newParagraph = false
        for span in spans {
            var part = span.run.Text
            if let selection {
                if span.range.location >= NSMaxRange(selection) { break }
                let range = NSIntersectionRange(span.range, selection)
                guard range.length > 0 else { continue }
                if range != span.range { part = string.substring(with: range) }
            }
            if span.run.paragraph == true { newParagraph = true }
            if selection != nil && span.run.inert == true { continue }
            if !result.isEmpty {
                if newParagraph { result += "\n" }
                else if span.run.joined != true { result += " " }
            }
            result += part
            newParagraph = false
        }
        return result
    }

    // Returns the text in a selection, less what the page doesn't let be selected.
    func selected(_ selection: NSRange) -> String {
        guard spans.contains(where: { $0.run.inert == true && NSIntersectionRange($0.range, selection).length > 0 }) else {
            return string.substring(with: selection)
        }
        var text = ""
        var gap = ""
        var end = selection.location
        for span in spans {
            let part = NSIntersectionRange(span.range, selection)
            guard part.length > 0 else { continue }
            // Keep one space or line break in place of what is left out.
            if part.location > end, gap != "\n" {
                gap = string.substring(with: NSRange(location: end, length: part.location - end))
            }
            end = NSMaxRange(part)
            if span.run.inert == true { continue }
            text += (text.isEmpty ? "" : gap) + string.substring(with: part)
            gap = ""
        }
        return text
    }

    func span(at point: CGPoint, fixed: Bool) -> Span? {
        spans.first { ($0.run.fixed == true) == fixed && $0.run.rect.contains(point) }
    }

    func position(at point: CGPoint, fixed: Bool = false) -> Int {
        // Text that runs the other way can come before what is to its left.
        if let span = span(at: point, fixed: fixed) {
            var offset = 0
            for char in span.run.Text {
                let next = offset + char.utf16.count
                let middle = (span.boundary(offset) + span.boundary(next)) / 2
                if span.run.rtl == true ? point.x > middle : point.x < middle { break }
                offset = next
            }
            return span.range.location + offset
        }
        for span in spans where (span.run.fixed == true) == fixed && point.y < span.run.rect.maxY {
            let before = span.run.rtl == true ? point.x >= span.run.rect.maxX : point.x <= span.run.rect.minX
            if point.y < span.run.rect.minY || before { return span.range.location }
        }
        return fixed ? string.length : spans.last(where: { $0.run.fixed != true }).map { NSMaxRange($0.range) } ?? 0
    }

    func find(_ query: String, after offset: Int) -> NSRange? {
        let tail = NSRange(location: offset, length: string.length - offset)
        let next = string.range(of: query, options: .caseInsensitive, range: tail)
        if next.location != NSNotFound { return next }
        let first = string.range(of: query, options: .caseInsensitive)
        return first.location == NSNotFound ? nil : first
    }
}
