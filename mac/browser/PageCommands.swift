import AppKit

extension Browser {
    @objc func find(_ sender: Any) {
        if let list = commandPanel?.body as? CommandList {
            list.search.selectText(sender)
            return
        }
        if let list = commandPanel?.body as? NetworkDomains {
            list.search.selectText(sender)
            return
        }
        if panel?.findInInspector(next: false) == true { return }
        search.isHidden = false
        search.selectText(sender)
    }

    @objc func findNext(_ sender: Any) {
        if panel?.findInInspector(next: true) == true { return }
        if search.stringValue.isEmpty {
            if search.isHidden { find(sender) } else { closeFind() }
            return
        }
        guard !scroll.holdingPage, let view = scroll.documentView as? PageView else { return }
        status.stringValue = view.find(search.stringValue) ? window.title : "No matches"
    }

    func closeFind() {
        search.isHidden = true
        status.stringValue = window.title
        window.makeFirstResponder(scroll.documentView)
    }

    @objc func zoomIn(_ sender: Any) { setZoom(zoomIndex + 1) }
    @objc func zoomOut(_ sender: Any) { setZoom(zoomIndex - 1) }
    @objc func actualSize(_ sender: Any) { setZoom(Self.actualSizeIndex) }

    func zoom(by steps: Int) {
        setZoom(max(0, min(Self.zoomLevels.count - 1, zoomIndex + steps)))
    }

    private func setZoom(_ index: Int) {
        guard Self.zoomLevels.indices.contains(index), index != zoomIndex else { return }
        let percent = Self.zoomLevels[index]
        applyZoom(percent)
        guard displayed == generation, let owner, let host = DomainSettings.domain(for: displayedURL) else { return }
        if isPrivate {
            owner.privateZoom[host] = percent == 100 ? nil : percent
        } else {
            owner[domain: host].zoom = percent
        }
        for tab in owner.browsers where tab !== self && tab.isPrivate == isPrivate {
            tab.updateSiteZoom(percent, for: host)
        }
    }

    func applyZoom(_ percent: Int) {
        guard selectZoom(percent) else { return }
        if latest != nil || displayed == generation { render(force: false) }
    }

    @discardableResult
    func selectZoom(_ percent: Int) -> Bool {
        let index = Self.zoomLevels.firstIndex(of: percent) ?? Self.actualSizeIndex
        guard index != zoomIndex else { return false }
        zoomIndex = index
        zoomButton.title = "\(Self.zoomLevels[index])%"
        return true
    }
}
