import AppKit

extension Application {
    func installMenus() {
        let menu = NSMenu()
        for (name, entries) in [
            ("else", [("Quit else", "terminate:", "q")]),
            (
                "File",
                [("New Tab", "newTab:", "t"), ("New Window", "newWindow:", "n"),
                 ("New Private Window", "newPrivateWindow:", "n"), ("Close", "performClose:", "w")]
            ),
            (
                "Edit",
                [
                    ("Cut", "cut:", "x"), ("Copy", "copy:", "c"),
                    ("Paste", "paste:", "v"), ("Select All", "selectAll:", "a"),
                ]
            ),
            (
                "Go",
                [
                    ("Find", "find:", "f"), ("Find Next", "findNext:", "g"), ("Open Location", "focus:", "l"),
                    ("Reload", "reload:", "r"), ("Back", "back:", "["), ("Forward", "forward:", "]"),
                    ("Stop", "stop:", "."), ("Open Tabs", "showTabs:", "T"),
                ]
            ),
            (
                "View",
                [
                    ("Zoom In", "zoomIn:", "+"), ("Zoom Out", "zoomOut:", "-"), ("Actual Size", "actualSize:", "0"),
                    ("Toggle Developer Panel", "toggleDeveloperPanel:", "i"),
                    ("Pick Element", "pickElement:", "c"), ("View Source", "viewSource:", "u"),
                ]
            ),
            ("Privacy", []),
            ("History", []),
            ("Favourites", []),
            (
                "Window",
                [
                    ("Minimize", "performMiniaturize:", "m"), ("Next Tab", "selectNextTab:", "}"),
                    ("Previous Tab", "selectPreviousTab:", "{"),
                    ("Move Tab to New Window", "moveTabToNewWindow:", ""),
                ]
            ),
            ("Help", []),
        ] {
            let submenu = NSMenu(title: name)
            menu.addItem(withTitle: name, action: nil, keyEquivalent: "").submenu = submenu
            if name == "Favourites" || name == "History" || name == "Privacy" {
                submenu.autoenablesItems = false
                submenu.delegate = self
                menuNeedsUpdate(submenu)
            }
            if name == "else" {
                submenu.addItem(withTitle: "About Else", action: #selector(showAbout), keyEquivalent: "").target = self
                submenu.addItem(.separator())
                submenu.addItem(withTitle: "Settings…", action: #selector(showPreferences), keyEquivalent: ",").target = self
                submenu.addItem(.separator())
            }
            if name == "Window" { NSApp.windowsMenu = submenu }
            if name == "Help" {
                NSApp.helpMenu = submenu
                addHelpItems(to: submenu)
            }
            for (title, action, key) in entries {
                let item = submenu.addItem(withTitle: title, action: Selector(action), keyEquivalent: key)
                if action == "newTab:" || action == "newWindow:" { item.target = self }
                if action == "newPrivateWindow:" {
                    item.target = self
                    item.keyEquivalentModifierMask = [.command, .shift]
                }
                if action == "toggleDeveloperPanel:" || action == "viewSource:" {
                    item.keyEquivalentModifierMask = [.command, .option]
                }
                if action == "showTabs:" || action == "pickElement:" { item.keyEquivalentModifierMask = [.command, .shift] }
                if action == "zoomIn:" {
                    // Also accept Command-= on keyboards with a shifted plus sign.
                    let alternate = submenu.addItem(withTitle: title, action: item.action, keyEquivalent: "=")
                    alternate.isHidden = true
                    alternate.allowsKeyEquivalentWhenHidden = true
                    commands.append(alternate)
                }
                if action == "actualSize:" {
                    submenu.addItem(.separator())
                    for (index, format) in ["HTML", "MD", "TXT"].enumerated() {
                        let view = submenu.addItem(withTitle: "Show " + format, action: #selector(Browser.showFormat(_:)),
                                                   keyEquivalent: String(index + 1))
                        view.representedObject = format
                        commands.append(view)
                    }
                    submenu.addItem(.separator())
                }
                if name == "Go" || name == "View" { commands.append(item) }
            }
        }
        NSApp.mainMenu = menu
    }

    private func addHelpItems(to menu: NSMenu) {
        func link(_ title: String, _ address: String) {
            let item = menu.addItem(withTitle: title, action: #selector(openHelpItem(_:)), keyEquivalent: "")
            item.target = self
            item.representedObject = address
        }
        link("Else Help", "else:help")
        link("Keyboard Shortcuts", "else:help/shortcuts")
        link("Commands", "else:commands")
        link("Browser Compatibility", "else:help/compatibility")
        menu.addItem(.separator())
        commands.append(menu.addItem(withTitle: "Report a Bug…", action: #selector(Browser.reportBug), keyEquivalent: ""))
        link("Report a Security Issue…", "https://github.com/elsebrowser/else/security/advisories/new")
        menu.addItem(.separator())
        link("Else Website", "https://elsebrowser.com/")
        link("FAQ", "https://elsebrowser.com/faq")
        link("Release Notes", "https://github.com/elsebrowser/else/releases")
    }

    @objc private func openHelpItem(_ item: NSMenuItem) {
        guard let address = item.representedObject as? String else { return }
        if isBundledPage(address) {
            openBuiltInPage(address)
        } else if let url = URL(string: address) {
            NSWorkspace.shared.open(url)
        }
    }
}

extension Application: NSMenuDelegate {
    var currentBrowser: Browser? { browsers.first { $0.window === NSApp.keyWindow } }

    func menuNeedsUpdate(_ menu: NSMenu) {
        if menu.title == "Privacy" {
            if menu.numberOfItems > 0 {
                menu.item(withTitle: "Allow Cookies")?.state = allowCookies ? .on : .off
                return
            }
            menu.autoenablesItems = true
            menu.addItem(withTitle: "Privacy Policy", action: #selector(showPrivacyPolicy), keyEquivalent: "").target = self
            menu.addItem(.separator())
            menu.addItem(withTitle: "Clear Browsing Data…", action: #selector(clearBrowsingData), keyEquivalent: "").target = self
            menu.addItem(.separator())
            let scripts = menu.addItem(withTitle: "Allow JavaScript on This Site", action: #selector(Browser.toggleSiteScripts(_:)), keyEquivalent: "j")
            commands.append(scripts)
            let temporary = menu.addItem(withTitle: "Allow JavaScript Temporarily", action: #selector(Browser.toggleTemporaryScripts(_:)), keyEquivalent: "J")
            temporary.keyEquivalentModifierMask = [.command, .shift]
            commands.append(temporary)
            let toggle = menu.addItem(withTitle: "Allow Cookies", action: #selector(toggleCookies), keyEquivalent: "")
            toggle.target = self
            toggle.state = allowCookies ? .on : .off
            menu.addItem(withTitle: "Clear HTTP Cache", action: #selector(clearCache), keyEquivalent: "").target = self
            menu.addItem(withTitle: "Clear Cookies", action: #selector(clearCookies), keyEquivalent: "").target = self
            return
        }
        menu.removeAllItems()
        if menu.title == "History" {
            addSessionItems(to: menu)
            menu.addItem(withTitle: "Show History", action: #selector(showHistory), keyEquivalent: "").target = self
            let remember = menu.addItem(withTitle: "Remember History", action: #selector(toggleHistory), keyEquivalent: "")
            remember.target = self
            remember.state = rememberHistory ? .on : .off
            let clear = menu.addItem(withTitle: "Clear History…", action: #selector(clearHistory), keyEquivalent: "")
            clear.target = self
            clear.isEnabled = !history.entries.isEmpty
            appendPages(history, to: menu)
            return
        }
        let browser = currentBrowser
        let toggle = menu.addItem(withTitle: browser?.favouriteAction ?? "Add to Favourites",
                                  action: #selector(toggleBookmark), keyEquivalent: "d")
        toggle.target = self
        toggle.isEnabled = browser?.canFavourite == true
        let show = menu.addItem(withTitle: "Show Favourites", action: #selector(showFavourites), keyEquivalent: "")
        show.target = self
        show.isEnabled = browser != nil
        menu.addItem(withTitle: "Show RSS Feeds", action: #selector(showRSS), keyEquivalent: "").target = self
        appendPages(bookmarks, to: menu)
    }

    @objc private func showHistory(_ sender: Any) { currentBrowser?.openAddress("else:history") }

    private func appendPages(_ pages: SavedPages, to menu: NSMenu) {
        menu.addItem(.separator())
        if pages.readError != nil {
            menu.addItem(withTitle: "Couldn’t read \(menu.title)", action: nil, keyEquivalent: "").isEnabled = false
        }
        for page in pages.entries where SavedPages.webPage(page.address) {
            let title = page.title.isEmpty ? page.address : page.title
            let item = menu.addItem(withTitle: String(title.prefix(90)), action: #selector(openSaved), keyEquivalent: "")
            item.target = self
            item.representedObject = page.address
            item.toolTip = page.address
        }
    }

    @objc private func openSaved(_ item: NSMenuItem) {
        if let address = item.representedObject as? String { currentBrowser?.openAddress(address) }
    }

    @objc private func showRSS(_ sender: Any) { currentBrowser?.openAddress("else:rss") }

    @objc private func showFavourites(_ sender: Any) { currentBrowser?.showFavourites() }

    @objc private func toggleBookmark(_ sender: Any) { currentBrowser?.toggleFavourite() }
}
