import Foundation

// One preferences dictionary per host. Changing a setting leaves the others intact.
struct DomainSettings {
    fileprivate var values: [String: Any] = [:]

    var javaScript: Bool? {
        get { values["javaScript"] as? Bool }
        set { values["javaScript"] = newValue }
    }

    var zoom: Int? {
        get { values["zoom"] as? Int }
        set { values["zoom"] = newValue == 100 ? nil : newValue }
    }

    // The address bar accepts bare hosts as well as full URLs.
    static func domain(for address: String) -> String? {
        let text = address.starts(with: /^[A-Za-z][A-Za-z0-9+.\-]*:\/\//) ? address : "https://" + address
        guard let url = URL(string: text), let scheme = url.scheme?.lowercased(),
              scheme == "https" || scheme == "http", url.user == nil, url.password == nil,
              var host = url.host?.lowercased() else { return nil }
        if host.hasSuffix(".") { host.removeLast() }
        return host.isEmpty ? nil : host
    }
}

extension Application {
    subscript(domain host: String) -> DomainSettings {
        get {
            let values = defaults.dictionary(forKey: "DomainSettings")?[host] as? [String: Any]
            return DomainSettings(values: values ?? [:])
        }
        set {
            var domains = defaults.dictionary(forKey: "DomainSettings") ?? [:]
            domains[host] = newValue.values.isEmpty ? nil : newValue.values
            defaults.set(domains, forKey: "DomainSettings")
        }
    }

    var savedJavaScript: [String: Bool] {
        let domains = defaults.dictionary(forKey: "DomainSettings") ?? [:]
        return domains.compactMapValues { ($0 as? [String: Any])?["javaScript"] as? Bool }
    }

    func clearDomainSettings() {
        privateJavaScript.removeAll()
        privateScriptDefault = nil
        for tab in browsers { tab.temporaryScriptHost = nil }
        privateZoom.removeAll()
        defaults.removeObject(forKey: "DomainSettings")
    }
}
