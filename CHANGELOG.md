# Else Browser release history

## 0.1.0 (alpha) — 2027-01-01

Else is an independent, open-source browser for macOS with a rendering engine written in Go. Try it on public pages first. Some sites still render incorrectly or fail to load, and we recommend avoiding sensitive accounts and banking during the alpha.

### Reading and customisation

1. **Three ways to read** — Press ⌘1 for the original page, ⌘2 for Markdown or ⌘3 for plain text with numbered links.
2. **Live website CSS** — Type `!css` in the address bar to edit the current host’s stylesheet. Changes save automatically and appear as you type.
3. **Reader styles** — Customise the Markdown view in Settings → Reading, or write CSS for all websites or a specific path.
4. **Text selection** — Select and copy page text even when a site’s CSS disables selection.
5. **Reading time** — Use `!count` to estimate reading time and count words in a selection or the whole page.

### Tabs, feeds and saved pages

6. **Tab search** — Type `!tabs` followed by part of a title or address to find a tab across windows.
7. **Session restore** — Opt in to save your windows and tabs, then reopen them at launch or from the History menu.
8. **Favourites and history** — Press ⌘D to save a page. Search saved pages with `!favourites` or recent visits with `!history`.
9. **Page reminders** — Enter `!remind 2h Read this` to get a macOS notification that takes you back to the page.
10. **Feed reader** — Subscribe to RSS feeds, catch up on unread articles with `!rss` and move subscriptions between readers with OPML.

### Privacy and site controls

11. **Private tabs** — Each private tab has its own temporary cookies and cache. Private visits stay out of saved history and sessions.
12. **JavaScript controls** — Press ⌘J to toggle scripts for the current host or ⇧⌘J to allow them temporarily in one tab.
13. **Domain blocking** — Use `!network` to see which domains a page contacted and block future requests for resources from a domain.
14. **Cookie controls** — Else blocks third-party cookies on embedded requests. Open `!cookies` to inspect saved cookies or opt out of optional cookies on supported banners.
15. **Trusted fonts** — Choose “Use trusted fonts only” to ignore fonts supplied by websites.

### Browser engine and tools

16. **Independent rendering engine** — Else parses HTML, lays out pages with CSS Grid and Flexbox, and runs JavaScript with Ekuma.
17. **Process isolation** — The signed macOS app runs page rendering, JavaScript and media decoding in separate sandboxes.
18. **HTTPS for remote sites** — Else requires TLS 1.3 for remote pages. Local development servers can use HTTP on localhost and loopback addresses.
19. **Developer panel** — Press ⌥⌘I to inspect network requests, read console messages and investigate blocked resources.
20. **Command-line browser** — Run `bin/else-browser -i example.com` to read a page in the terminal and follow numbered links.
