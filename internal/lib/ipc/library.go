package ipc

// LibraryPage carries just the visible portion of the local library.
type LibraryPage struct {
	Query                  string
	Previous, Next, Failed bool
	Rows                   []LibraryEntry
}

type LibraryEntry struct {
	Title, Address string
}

// RSSPage contains only the current slice of the local reader.
type RSSPage struct {
	Feeds                                      []string
	Selected                                   string
	SelectedIndex                              int
	Unread, Previous, Next, Failed, Refreshing bool
	Rows                                       []RSSRow
}

type RSSRow struct {
	Source, Title, Link, Text, Date string
	Read                            bool
}
