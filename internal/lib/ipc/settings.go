package ipc

// Settings contains only the state needed to render about:settings.
type Settings struct {
	ReaderCSS       *string       `json:"readerCSS,omitempty"`
	LibraryStats    *LibraryStats `json:"libraryStats,omitempty"`
	DenyRules       []string      `json:"denyRules,omitzero"`
	ChallengeHosts  []string      `json:"challengeHosts,omitzero"`
	UserAgent       string        `json:"userAgent,omitempty"`
	TraceAPIs       bool          `json:"traceAPIs,omitempty"`
	Cookies         *CookiePage   `json:"cookies,omitempty"`
	SaveSessions    bool          `json:"saveSessions"`
	Restore         bool          `json:"restore"`
	CanForget       bool          `json:"canForget"`
	RememberHistory bool          `json:"rememberHistory"`
	CanClearHistory bool          `json:"canClearHistory"`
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
