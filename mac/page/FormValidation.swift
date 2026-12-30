import Foundation
import JavaScriptCore

extension FormControl {
    var initialValue: String {
        switch kind {
        case "color": return matches(value, "#[0-9a-fA-F]{6}") ? value.lowercased() : "#000000"
        case "range":
            let low = min.flatMap(decimal) ?? 0
            let high = max.flatMap(decimal) ?? 100
            let start = decimal(value) ?? (low + high) / 2
            var result = Swift.max(low, Swift.min(high, start))
            if step?.lowercased() != "any" && high > low {
                let interval = step.flatMap(decimal).flatMap { $0 > 0 ? $0 : nil } ?? 1
                let base = min.flatMap(decimal) ?? decimal(value) ?? 0
                var units = (result - base) / interval
                var rounded = Decimal()
                NSDecimalRound(&rounded, &units, 0, .plain)
                result = base + rounded * interval
                if result > high { result -= interval }
            }
            return String(describing: result)
        case "date", "time", "datetime-local", "week", "month", "number":
            return scalar(value) == nil ? "" : value
        default: return value
        }
    }

    func normalized(_ raw: String?) -> String? {
        guard let raw else { return nil }
        let whitespace = CharacterSet(charactersIn: " \t\n\r\u{c}")
        switch kind {
        case "email" where multiple == true:
            return raw.components(separatedBy: ",").map { $0.trimmingCharacters(in: whitespace) }.joined(separator: ",")
        case "email", "url": return raw.trimmingCharacters(in: whitespace)
        case "datetime-local": return raw.replacingOccurrences(of: " ", with: "T")
        default: return raw
        }
    }

    func validationError(_ raw: String?) -> String? {
        if ["hidden", "button", "submit", "reset"].contains(kind) { return nil }
        let missing = "Please complete the required field"
        if kind == "checkbox" { return required && raw == nil ? missing : nil }
        if readOnly && kind != "range" && kind != "color" { return nil }
        guard let text = raw, !text.isEmpty else {
            return required || kind == "range" || kind == "color" ? missing : nil
        }
        if kind == "color" { return matches(text, "#[0-9a-fA-F]{6}") ? nil : "Enter a hexadecimal color" }
        if ["number", "range", "date", "month", "week", "time", "datetime-local"].contains(kind) {
            return numericError(text)
        }
        let values = kind == "email" && multiple == true ? text.components(separatedBy: ",") : [text]
        if kind == "email" {
            let label = "[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?"
            let email = #"[a-zA-Z0-9.!#$%&'*+/=?^_`{|}~-]+@"# + label + "(?:\\." + label + ")*"
            if !values.allSatisfy({ matches($0, email) }) { return "Enter a valid email address" }
        }
        if kind == "url" {
            guard let url = URL(string: text), let scheme = url.scheme, !["http", "https", "ftp"].contains(scheme.lowercased()) || url.host?.isEmpty == false
            else { return "Enter an absolute URL" }
        }
        if kind != "textarea", let pattern, !matchesPattern(values, pattern) {
            return "Please match the requested format"
        }
        // HTML applies length constraints only to user edits.
        if text != value {
            if let minLength, text.utf16.count < minLength { return "Enter at least \(minLength) characters" }
            if let maxLength, text.utf16.count > maxLength { return "Enter at most \(maxLength) characters" }
        }
        return nil
    }

    // Pass the pattern as data to the platform RegExp constructor. No page
    // script is evaluated. HTML ignores syntactically invalid patterns.
    private func matchesPattern(_ values: [String], _ pattern: String) -> Bool {
        guard let context = JSContext(), let constructor = context.objectForKeyedSubscript("RegExp"),
              let regex = constructor.construct(withArguments: ["^(?:\(pattern))$", "v"]),
              context.exception == nil else { return true }
        return values.allSatisfy { regex.invokeMethod("test", withArguments: [$0])?.toBool() == true }
    }

    private func matches(_ text: String, _ pattern: String) -> Bool {
        guard let regex = try? NSRegularExpression(pattern: "\\A(?:\(pattern))\\z") else { return true }
        return regex.firstMatch(in: text, range: NSRange(text.startIndex..., in: text)) != nil
    }

    private func numericError(_ text: String) -> String? {
        guard let number = scalar(text) else { return "Enter a valid \(kind) value" }
        let lower = min.flatMap(scalar) ?? (kind == "range" ? 0 : nil)
        let upper = max.flatMap(scalar) ?? (kind == "range" ? 100 : nil)
        if let lower, let upper, kind == "time", lower > upper {
            if number < lower && number > upper { return "Enter a time within the allowed interval" }
        } else {
            if let lower, number < lower { return "Value is below the minimum" }
            if let upper, number > upper { return "Value is above the maximum" }
        }
        if step?.lowercased() == "any" { return nil }
        let interval = step.flatMap(decimal).flatMap { $0 > 0 ? $0 : nil } ?? (kind == "time" || kind == "datetime-local" ? 60 : 1)
        let base = min.flatMap(scalar) ?? scalar(value) ?? 0
        var units = (number - base) / interval
        var rounded = Decimal()
        NSDecimalRound(&rounded, &units, 0, .plain)
        return rounded == units ? nil : "Choose a value in increments of \(interval)"
    }

    private func decimal(_ text: String) -> Decimal? {
        guard matches(text, #"-?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)(?:[Ee][+-]?[0-9]+)?"#) else { return nil }
        return Decimal(string: text, locale: Locale(identifier: "en_US_POSIX"))
    }

    // Use civil days and seconds in UTC so daylight saving never affects a step.
    private func scalar(_ text: String) -> Decimal? {
        switch kind {
        case "number", "range": return decimal(text)
        case "time": return seconds(text)
        case "datetime-local":
            let pair = text.split(omittingEmptySubsequences: false, whereSeparator: { $0 == "T" || $0 == " " })
            guard pair.count == 2, let day = days(String(pair[0])), let time = seconds(String(pair[1])) else { return nil }
            return day * 86400 + time
        case "date": return days(text)
        case "month":
            guard matches(text, "[0-9]{4,}-[0-9]{2}"), let year = Int(text.dropLast(3)), year > 0,
                  let month = Int(text.suffix(2)), (1...12).contains(month) else { return nil }
            return (Decimal(year) - 1970) * 12 + Decimal(month - 1)
        case "week":
            guard matches(text, "[0-9]{4,}-W[0-9]{2}"), let year = Int(text.dropLast(4)), (1...99999).contains(year),
                  let week = Int(text.suffix(2)) else { return nil }
            var calendar = Calendar(identifier: .iso8601)
            calendar.timeZone = .gmt
            let components = DateComponents(weekday: 2, weekOfYear: week, yearForWeekOfYear: year)
            guard let date = calendar.date(from: components), calendar.date(date, matchesComponents: components) else { return nil }
            return Decimal(Int(date.timeIntervalSince1970 / 86400) + 3) / 7
        default: return nil
        }
    }

    private func days(_ text: String) -> Decimal? {
        guard matches(text, "[0-9]{4,}-[0-9]{2}-[0-9]{2}") else { return nil }
        let parts = text.split(separator: "-").compactMap { Int($0) }
        guard parts.count == 3, (1...99999).contains(parts[0]) else { return nil }
        var calendar = Calendar(identifier: .iso8601)
        calendar.timeZone = .gmt
        let components = DateComponents(year: parts[0], month: parts[1], day: parts[2])
        guard let date = calendar.date(from: components), calendar.date(date, matchesComponents: components) else { return nil }
        return Decimal(Int(date.timeIntervalSince1970 / 86400))
    }

    private func seconds(_ text: String) -> Decimal? {
        guard matches(text, #"(?:[01][0-9]|2[0-3]):[0-5][0-9](?::[0-5][0-9](?:\.[0-9]{1,3})?)?"#) else { return nil }
        let parts = text.split(separator: ":").compactMap { decimal(String($0)) }
        guard parts.count >= 2 else { return nil }
        return parts[0] * 3600 + parts[1] * 60 + (parts.count == 3 ? parts[2] : 0)
    }
}
