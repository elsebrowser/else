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
