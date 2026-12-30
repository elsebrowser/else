import AppKit
import UserNotifications

struct PageReminder {
    static let prefix = "else.page."
    let address: String
    let isPrivate: Bool
    let date: Date
    let note: String

    init?(_ input: String, address: String, isPrivate: Bool, now: Date = Date()) {
        let parts = input.split(maxSplits: 1, omittingEmptySubsequences: true, whereSeparator: \.isWhitespace)
        guard let duration = parts.first, let unit = duration.last,
              let seconds = ["m": 60, "h": 3600, "d": 86400][unit.lowercased()],
              let count = Int(duration.dropLast()), count > 0, SavedPages.webPage(address) else { return nil }
        date = now.addingTimeInterval(Double(count) * Double(seconds))
        guard date < Date.distantFuture else { return nil }
        self.address = address
        self.isPrivate = isPrivate
        note = parts.count == 2 ? pageTitle(String(parts[1])) : ""
    }

    func request() -> UNNotificationRequest {
        let content = UNMutableNotificationContent()
        content.title = note.isEmpty ? "Page reminder" : note
        content.body = isPrivate ? "Reopen in a private tab" : URL(string: address)?.host ?? "Reopen page"
        content.sound = .default
        content.userInfo = ["address": address, "private": isPrivate]
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = .gmt
        let when = calendar.dateComponents([.timeZone, .year, .month, .day, .hour, .minute, .second], from: date)
        let trigger = UNCalendarNotificationTrigger(dateMatching: when, repeats: false)
        return UNNotificationRequest(identifier: Self.prefix + UUID().uuidString, content: content, trigger: trigger)
    }
}

extension Application: UNUserNotificationCenterDelegate {
    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter,
                                             willPresent notification: UNNotification) async -> UNNotificationPresentationOptions {
        [.banner, .list, .sound]
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        let request = response.notification.request
        guard response.actionIdentifier == UNNotificationDefaultActionIdentifier,
              request.identifier.hasPrefix(PageReminder.prefix),
              let address = request.content.userInfo["address"] as? String,
              let privateTab = request.content.userInfo["private"] as? Bool,
              SavedPages.webPage(address) else { return }
        await MainActor.run {
            let parent = currentBrowser
            let tab = makeBrowser(isPrivate: privateTab)
            tab.address.stringValue = address
            tab.show(tabOf: parent?.isPrivate == privateTab ? parent?.window : nil)
        }
    }
}

extension Browser {
    func remind(_ input: String) {
        if input.isEmpty || input == "list" {
            listReminders()
            return
        }
        guard displayed == generation, !scroll.holdingPage, SavedPages.webPage(displayedURL) else {
            showResult("Reminder", "Open a website first.")
            return
        }
        guard let reminder = PageReminder(input, address: displayedURL, isPrivate: isPrivate) else {
            showResult("Reminder", BrowserCommand.remind.usage)
            return
        }
        guard let url = URL(string: displayedURL) else { return }
        if isPrivate || formNavigation || url.query != nil || url.fragment != nil {
            let warning = NSTextField(wrappingLabelWithString:
                "macOS will save the full address and note outside this tab. They may contain private information.")
            warning.preferredMaxLayoutWidth = 340
            let save = ReminderButton("Save reminder") { [weak self] in self?.schedule(reminder) }
            let stack = NSStackView(views: [warning, save])
            stack.orientation = .vertical
            stack.alignment = .leading
            showPanel("Save this page reminder?", body: stack)
        } else {
            schedule(reminder)
        }
    }

    private func schedule(_ reminder: PageReminder) {
        showResult("Reminder", "Scheduling reminder…")
        Task { [weak self, weak panel = commandPanel] in
            let center = UNUserNotificationCenter.current()
            var message: String
            do {
                if try await center.requestAuthorization(options: [.alert, .sound]) {
                    guard reminder.date > Date() else { throw CocoaError(.userCancelled) }
                    try await center.add(reminder.request())
                    message = "Scheduled for " + reminder.date.formatted(date: .abbreviated, time: .shortened)
                } else {
                    message = "Allow notifications for Else in System Settings to set reminders."
                }
            } catch {
                message = "Couldn’t schedule reminder. " + error.localizedDescription
            }
            guard let self, let panel, panel.superview != nil, commandPanel === panel else { return }
            showResult("Reminder", message)
        }
    }

    private func listReminders(start: Int = 0) {
        showResult("Reminders", "Loading reminders…")
        Task { [weak self, weak panel = commandPanel] in
            let center = UNUserNotificationCenter.current()
            let items = await center.pendingNotificationRequests().compactMap { request -> (Date, String, String)? in
                guard request.identifier.hasPrefix(PageReminder.prefix),
                      let trigger = request.trigger as? UNCalendarNotificationTrigger,
                      let date = trigger.nextTriggerDate() else { return nil }
                return (date, request.content.title + " · " + request.content.body, request.identifier)
            }.sorted { $0.0 < $1.0 }
            guard let self, let panel, panel.superview != nil, commandPanel === panel else { return }
            if items.isEmpty {
                showResult("Reminders", "No pending reminders. Try !remind 2h Read this")
                return
            }
            let stack = NSStackView()
            stack.orientation = .vertical
            stack.alignment = .width
            let first = min(start, (items.count - 1) / 5 * 5)
            for (date, text, id) in items.dropFirst(first).prefix(5) {
                let label = NSTextField(labelWithString: text + "\n" + date.formatted(date: .abbreviated, time: .shortened))
                label.maximumNumberOfLines = 2
                label.lineBreakMode = .byTruncatingTail
                label.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
                let cancel = ReminderButton("Cancel") { [weak self] in
                    center.removePendingNotificationRequests(withIdentifiers: [id])
                    self?.listReminders(start: first)
                }
                stack.addArrangedSubview(NSStackView(views: [label, NSView(), cancel]))
            }
            if items.count > 5 {
                let footer = NSStackView(views: [NSView()])
                for (title, offset) in [("Previous", first - 5), ("Next", first + 5)] where items.indices.contains(offset) {
                    footer.addArrangedSubview(ReminderButton(title) { [weak self] in self?.listReminders(start: offset) })
                }
                stack.addArrangedSubview(footer)
            }
            showPanel("Reminders", body: stack)
        }
    }
}

private final class ReminderButton: NSButton {
    private let handler: () -> Void
    init(_ title: String, handler: @escaping () -> Void) {
        self.handler = handler
        super.init(frame: .zero)
        self.title = title
        bezelStyle = .rounded
        target = self
        action = #selector(performAction)
    }

    required init?(coder: NSCoder) { fatalError() }
    @objc private func performAction() { handler() }
}
