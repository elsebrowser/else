package ipc

// Settings contains only the state needed to render else:settings.
type Settings struct {
	JavaScriptSites map[string]bool `json:"javaScriptSites,omitempty"`
	PrivateScripts  bool            `json:"privateScripts,omitempty"`

	JavaScriptLocked bool          `json:"javaScriptLocked,omitempty"`
	Section          string        `json:"section,omitempty"`
	StyleMode        string        `json:"styleMode,omitempty"`
	StyleCSS         *string       `json:"styleCSS,omitempty"`
	StyleSite        string        `json:"styleSite,omitempty"`
	StyleSites       []string      `json:"styleSites,omitempty"`
	LibraryStats     *LibraryStats `json:"libraryStats,omitempty"`
	DenyRules        []string      `json:"denyRules,omitzero"`
	ChallengeHosts   []string      `json:"challengeHosts,omitzero"`
	UserAgent        string        `json:"userAgent,omitempty"`
	TraceAPIs        bool          `json:"traceAPIs,omitempty"`
	Cookies          *CookiePage   `json:"cookies,omitempty"`
	SaveSessions     bool          `json:"saveSessions"`
	Restore          bool          `json:"restore"`
	CanForget        bool          `json:"canForget"`
	FeedRefresh      int           `json:"feedRefresh"`
	RememberHistory  bool          `json:"rememberHistory"`
	CanClearHistory  bool          `json:"canClearHistory"`
}

// CookiePage contains one page of metadata. Values stay in the cookie stores.
type CookiePage struct {
	Allowed, Previous, Next bool
	Query, Status, Issue    string
	Rows                    []CookieRow
}

type CookieRow struct {
	ID, Site, Name, Storage, Domain, Path string
	HTTPOnly, Strict                      bool
}
