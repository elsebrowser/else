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
                    ("Stop", "stop:", "."),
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
                if action == "pickElement:" { item.keyEquivalentModifierMask = [.command, .shift] }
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
                        view.keyEquivalentModifierMask = [.command, .option]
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
}
