import AppKit

@MainActor
final class ReportForm: NSObject {
    private let alert = NSAlert()
    let mode = NSSegmentedControl(labels: ["Standard", "Detailed"], trackingMode: .selectOne, target: nil, action: nil)
    let note = NSTextField(string: "")
    let address = NSTextField(string: "")
    let includeAddress = NSButton(checkboxWithTitle: "Page address", target: nil, action: nil)
    let activity = NSButton(checkboxWithTitle: "Interaction details, including coordinates and element names", target: nil, action: nil)
    let console = NSButton(checkboxWithTitle: "Page console messages", target: nil, action: nil)
    let crash = NSButton(checkboxWithTitle: "Page and renderer errors (may include an earlier page)", target: nil, action: nil)
    let screenshot = NSButton(checkboxWithTitle: "Screenshot of the visible page", target: nil, action: nil)
    private let isPrivate: Bool
    private let explanation = NSTextField(wrappingLabelWithString: "")

    struct Options {
        var address = false
        var activity = false
        var console = false
        var crash = false
        var screenshot = false
    }

    var options: Options {
        guard mode.selectedSegment == 1 else { return Options() }
        return Options(address: includeAddress.state == .on, activity: !isPrivate && activity.state == .on,
                       console: console.state == .on, crash: crash.state == .on, screenshot: screenshot.state == .on)
    }

    init(address url: String, isPrivate: Bool) {
        self.isPrivate = isPrivate
        super.init()
        alert.messageText = "Report a bug"
        alert.icon = NSImage(systemSymbolName: "ant", accessibilityDescription: nil)
        alert.addButton(withTitle: "Save Report")
        alert.addButton(withTitle: "Cancel")
        note.placeholderString = "What went wrong? (optional)"
        note.setAccessibilityLabel("Bug description")
        address.stringValue = url
        address.setAccessibilityLabel("Page address")
        mode.selectedSegment = 0
        mode.target = self
        mode.action = #selector(update)
        includeAddress.target = self
        includeAddress.action = #selector(update)
        if isPrivate { activity.title = "Interaction history is off in private windows" }
        let fields = NSView(frame: NSMakeRect(0, 0, 440, 294))
        func add(_ view: NSView, _ y: CGFloat, _ height: CGFloat = 24) {
            view.frame = NSMakeRect(0, y, 440, height)
            fields.addSubview(view)
        }
        add(note, 268)
        add(mode, 232, 28)
        add(explanation, 184, 44)
        add(includeAddress, 158)
        add(address, 130)
        add(activity, 96)
        add(console, 66)
        add(crash, 36)
        add(screenshot, 6)
        alert.accessoryView = fields
        alert.window.initialFirstResponder = note
        update()
    }

    @objc func update() {
        let detailed = mode.selectedSegment == 1
        alert.informativeText = "Saved only on this Mac. Includes your note, system and build details, app memory, viewport and renderer status."
        if !isPrivate { alert.informativeText += " Includes event types and timings for this page." }
        explanation.stringValue = detailed
            ? "Selected details may contain private information. Uncheck anything you want to omit."
            : "Standard reports omit page content and addresses. Choose Detailed to add any of the items below."
        if detailed && !includeAddress.isEnabled {
            includeAddress.state = .on
            activity.state = isPrivate ? .off : .on
            console.state = .on
            crash.state = .on
        }
        for button in [includeAddress, activity, console, crash, screenshot] {
            button.isEnabled = detailed
            if !detailed { button.state = .off }
        }
        if isPrivate { activity.isEnabled = false }
        address.isHidden = !options.address
    }

    func error(_ message: String) { alert.informativeText = message }

    func edit(in window: NSWindow) async -> Bool {
        await alert.beginSheetModal(for: window) == .alertFirstButtonReturn
    }
}

extension Browser {
    func showPublicBugReport() async {
        let alert = NSAlert()
        alert.messageText = "Report a Bug"
        alert.icon = NSImage(systemSymbolName: "ant", accessibilityDescription: nil)
        alert.informativeText = """
        Describe what you did, what you expected and what happened. GitHub issues are public. Leave out personal information.

        Else doesn’t save a report or send these details to GitHub.

        \(appEnvironment.publicDetails)
        """
        alert.accessoryView = NSButton(title: "Copy Details", target: self, action: #selector(copyBugDetails(_:)))
        alert.addButton(withTitle: "Open GitHub Issues")
        alert.addButton(withTitle: "Cancel")
        guard await alert.beginSheetModal(for: window) == .alertFirstButtonReturn else { return }
        let url = URL(string: "https://github.com/elsebrowser/else/issues/new")!
        if !NSWorkspace.shared.open(url) {
            showResult("Couldn’t open GitHub Issues", url.absoluteString)
        }
    }

    @objc private func copyBugDetails(_ sender: NSButton) {
        let board = NSPasteboard.general
        board.clearContents()
        if board.setString(appEnvironment.publicDetails, forType: .string) {
            sender.title = "Copied"
        }
    }
}
