# Else commands

Press **⌘L** and type `!` to see the commands. Keep typing to narrow the list,
or use the arrow keys to choose one. Press **Return** to run it, **Tab** to
complete its name or **Escape** to dismiss the suggestions.

## !help

Open the offline Else manual in a new tab. Choose a topic in the sidebar. Type `else:commands` for this command reference.

## !bug

Open **Help → Report a Bug…**. The bug button in the toolbar opens the same dialog.

## !cert

Show the current page’s HTTPS certificate, including its issuer, validity dates and SHA-256 fingerprint. Clicking the lock in the address bar opens the same panel.

## !cookies

Open Settings → Cookies. Search by website or cookie name and remove individual cookies. Cookie values stay hidden.

Check **Opt out of optional cookies and hide cookie notices** once to decline supported banners in regular and private windows. Right-click the address bar for the outcome or choose **Show cookie notice**. Third-party cookies on embedded requests stay blocked either way.

## !count

Run `!count` to count the entire rendered page, including text below the
visible area. Select a passage first to count just that selection.

The result stays at the top of the page until you close it, run another
command or navigate away. It shows paragraphs, words, letters, all characters
and estimated reading time at 200 words per minute.

Each nonempty text block counts as a paragraph, including headings and list
items. Wrapping onto another line doesn’t add a paragraph. Letters exclude
spaces, digits and punctuation.

## !favourites

Open `else:favourites` in the current tab. Search by title or address.
Click a site to open it or choose **Remove** to take it off the list.

Click the star beside the address or press **⌘D** to add or remove a favourite.

## !history

Search saved browsing history by title or address. Click a page to revisit it
or choose **Remove** to forget that entry. Private visits are never recorded.

## !images

Browse thumbnails and dimensions of images already loaded on the page. Click
a thumbnail to open its web address. Scroll the page to load lazy images,
then run the command again.

To copy or save a still PNG without another request, right-click the image on the page and choose Copy Image or Save Image to Downloads.

## !links

Browse the links on the current page. Each address appears once. Select a
link and choose **Open** to follow it.

Try `!links github.com` to show only addresses containing `github.com`.
Clear the filter to see all links again.

## !network

See the domains recorded for the current page. **Contacted** counts HTTP responses, including redirects, revalidations and error responses. **Blocked** counts requests stopped by domain rules. One domain can have both. Local cache hits and attempts without an HTTP response do not count as contacts.

**Cookie writes blocked** counts HTTP response cookies refused by browser policy. The page total includes all domains, even when filtering.

Try `!network example.org` to filter by hostname. Choose **Block** to add a host and its subdomains to the deny list or **Unblock** to remove a block. An exception such as `@@cdn.example.org` exempts only that host from domain blocking. Review saved rules in Settings → Security → Additional rules.

Changes affect all sites, including private tabs. Reload the page and run the command again to see updated counts. Direct visits still work.

## !remind

Try `!remind 2h Read this` or `!remind 15m`. Use **m** for minutes, **h** for
hours or **d** for days. Click the macOS notification to reopen the page.
Use `!remind` to see or cancel pending reminders.

macOS stores the full address with the local notification. Else asks before
saving a private page or an address containing a query or fragment.

## !rss

Open `else:rss` to read saved feeds, filter unread articles or import and export subscriptions as OPML. Open an RSS or Atom feed directly or choose **RSS** in a site’s format menu. In the feed view, click the star or press **⌘D** to subscribe or unsubscribe. Click Refresh to check now. Settings → General offers Manual (the default), Hourly, Daily and Weekly checks.

## !settings

Open `else:settings` in a new tab or press **⌘,**. Choose Reading to edit Markdown and website styles. Use **⌘1**, **⌘2** and **⌘3** to switch between HTML, Markdown and plain text.

## !tabs

Press **⇧⌘T** or type `!tabs` to search open tabs across windows. Try `!tabs github` to filter by title or address. Click a tab or use the arrow keys and Return to switch. Regular and private tabs have separate lists. Select an unloaded tab to reload it. **⌘-click** a link to open it in a background tab.
