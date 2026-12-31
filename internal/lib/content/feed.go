package content

// Feed contains only plain text and resolved article links.
type Feed struct {
	Title string    `json:"title"`
	Items []Article `json:"items"`
}

type Article struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Link  string `json:"link"`
	Text  string `json:"text"`
	Date  int64  `json:"date"`
}

func FeedType(media string) bool {
	switch media {
	case "application/rss+xml", "application/atom+xml", "application/xml", "text/xml":
		return true
	}
	return false
}
