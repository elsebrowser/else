// Package ipc defines the existing Swift–Go engine wire format.
// It has no dependencies on the browser, renderer or process lifecycle.
package ipc

import (
	"image"
	"io"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
)

const (
	ConcurrentTiles = "concurrent-v1"
	BinaryGeometry  = "binary-v2"
)

type StickyBand struct {
	Start  int `json:"start"`
	Top    int `json:"top"`
	Height int `json:"height"`
}

type StickyRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
	Top   int `json:"top"`
}

type Submission struct {
	Stream    io.ReadCloser `json:"-"`
	Submitter *int
	Form      int
	Fields    []Field
}

// Pointer is where the pointer is on the page, and on the layer that is fixed
// in front of it.
type Pointer struct {
	Page    image.Point `json:"page"`
	Fixed   image.Point `json:"fixed"`
	Pressed bool        `json:"pressed,omitempty"`
	Clicked bool        `json:"clicked,omitempty"` // the button came up again here
}

// Key is a key that the reader pressed, by the name that scripts have for it.
type Key struct {
	Key     string `json:"key"`
	Shift   bool   `json:"shift,omitempty"`
	Control bool   `json:"control,omitempty"`
	Alt     bool   `json:"alt,omitempty"`
	Meta    bool   `json:"meta,omitempty"`
}

// Use is what the reader did with a form control, by its ID: typed in it, so
// that it has a new value, or clicked it or pressed Return in it, or chose
// from a menu, so that it now has these options selected.
type Use struct {
	ID       int     `json:"id"`
	Value    *string `json:"value,omitempty"`
	Clicked  bool    `json:"clicked,omitempty"`
	Selected *[]int  `json:"selected,omitempty"`
}

type Request struct {
	OperationID   int64        `json:"operationID,omitempty"`
	UserActivated bool         `json:"userActivated,omitempty"`
	History       *LibraryPage `json:"history,omitempty"`
	RSS           *RSSPage     `json:"rss,omitempty"`
	Favourites    *LibraryPage `json:"favourites,omitempty"`
	Settings      *Settings    `json:"settings,omitempty"`
	// Motion says that the reader will ask for frames of what moves. Time is
	// in seconds from any start, and there is no pointer away from the page.
	Motion        bool     `json:"motion,omitempty"`
	ReducedMotion bool     `json:"reducedMotion,omitempty"`
	Time          float64  `json:"time,omitempty"`
	Pointer       *Pointer `json:"pointer,omitempty"`
	// Keys are those pressed since the last frame, for the page's scripts.
	Keys []Key `json:"keys,omitempty"`
	// Uses are what was done with form controls since then.
	Uses []Use `json:"uses,omitempty"`

	ScriptRestrictions content.ScriptRestrictions `json:"scriptRestrictions,omitzero"`

	Snapshot                 []byte              `json:"snapshot,omitempty"`
	PreviewVideos            bool                `json:"previewVideos,omitempty"`
	ReaderAI                 bool                `json:"readerAI,omitempty"`
	PreferredFormat          string              `json:"preferredFormat,omitempty"`
	Format                   string              `json:"format,omitempty"`
	Scrolled                 map[int]image.Point `json:"scrolled,omitempty"`
	DenyRules                []string            `json:"denyRules,omitzero"`
	ChallengeHosts           []string            `json:"challengeHosts,omitzero"`
	UserAgent                string              `json:"userAgent,omitempty"`
	LogResponses             bool                `json:"logResponses,omitempty"`
	TraceAPIs                bool                `json:"traceAPIs,omitempty"`
	DisableJavaScript        bool                `json:"disableJavaScript,omitempty"`
	JavaScriptSites          map[string]bool     `json:"javaScriptSites,omitempty"` // exact host overrides for the supervisor only
	UpdateStyles             bool                `json:"updateStyles,omitempty"`    // replace even when the last rule was removed
	WebStyles                map[string]string   `json:"webStyles,omitempty"`       // scope to CSS, empty key for all websites
	UserCSS                  []string            `json:"userCSS,omitempty"`         // only the matches sent to a renderer
	ReaderCSS                *string             `json:"readerCSS,omitempty"`
	CookieOptOut             bool                `json:"cookieOptOut,omitempty"`
	CookiePause              string              `json:"cookiePause,omitempty"`
	TrustedFontsOnly         bool                `json:"trustedFontsOnly,omitempty"`
	DisableDomainBlocking    bool                `json:"disableDomainBlocking,omitempty"`
	DisableCrossSiteBlocking bool                `json:"disableCrossSiteBlocking,omitempty"`

	RemoveCookie      *CookieInfo    `json:"removeCookie,omitempty"`
	StoredCookies     []StoredCookie `json:"storedCookies,omitempty"`
	ShareSource       bool           `json:"shareSource,omitempty"`
	PersistentScripts bool           `json:"persistentScripts,omitempty"`
	PersistentFonts   bool           `json:"persistentFonts,omitempty"`
	ScopedCookies     bool           `json:"scopedCookies,omitempty"`

	Staged              bool        `json:"staged,omitempty"`
	RequiresFormContext bool        `json:"requiresFormContext,omitempty"`
	Cookies             bool        `json:"cookies,omitempty"`
	Native              bool        `json:"native,omitempty"`
	Submission          *Submission `json:"submission,omitempty"`
	Progress            bool        `json:"progress,omitempty"`
	Scheduling          string      `json:"scheduling,omitempty"`
	RequestIDs          []int64     `json:"requestIDs,omitempty"`
	Priority            int         `json:"priority,omitempty"`
	Geometry            string      `json:"geometry,omitempty"`
	LayoutID            int64       `json:"layoutID,omitempty"`
	TileSize            int         `json:"tileSize,omitempty"`
	Column              int         `json:"column"`
	Row                 int         `json:"row"`
	RequestID           int64       `json:"requestID,omitempty"`
	Action              string      `json:"action,omitempty"`
	BackdropLayers      bool        `json:"backdropLayers,omitempty"`
	StickyBands         bool        `json:"stickyBands,omitempty"`
	StickyLayers        bool        `json:"stickyLayers,omitempty"`
	FixedLayers         bool        `json:"fixedLayers,omitempty"`
	Layer               string      `json:"layer,omitempty"`

	Formatted   bool    `json:"formatted,omitempty"`
	Node        int     `json:"node"`
	Initial     bool    `json:"initial"`
	Download    bool    `json:"download,omitempty"` // the user agreed to save the file this navigation offered
	PixelsOnly  bool    `json:"pixelsOnly"`
	PreviousTop int     `json:"previousTop,omitempty"`
	Top         int     `json:"top"`
	Viewport    int     `json:"viewport"`
	Generation  int     `json:"generation"`
	Width       int     `json:"width"`
	Scale       int     `json:"scale"`
	Zoom        float64 `json:"zoom"`
	Type        string  `json:"type"`
	URL         string  `json:"url"`
}

type Scroller struct {
	ID     int             `json:"id"`
	Bounds image.Rectangle `json:"bounds"`
	Min    image.Point     `json:"min"`
	Max    image.Point     `json:"max"`
	Offset image.Point     `json:"offset"`
}

// Motion is how a frame differs from the one before.
type Motion struct {
	TransitionsOnly bool              `json:"transitionsOnly,omitempty"`
	CookieOutcome   string            `json:"cookieOutcome,omitempty"`
	OpenTab         string            `json:"openTab,omitempty"`
	Changed         []image.Rectangle `json:"changed,omitempty"` // areas of the document
	Fixed           []image.Rectangle `json:"fixed,omitempty"`   // and of the layer in front
	Wake            *float64          `json:"wake,omitempty"`    // when the page next looks different, if it does
	Pointer         bool              `json:"pointer,omitempty"` // it changes with the pointer
	Moved           bool              `json:"moved,omitempty"`   // links or text are not where the last layout had them
	// Relayout says that the page needs a new layout, as its size or its
	// layers are different. The frame before stays as it was.
	Relayout bool `json:"relayout,omitempty"`
	// Prevented says that the page's scripts dealt with a click, so that a link
	// isn't to be followed.
	Prevented bool `json:"prevented,omitempty"`
	// Scripted says that the page's scripts hear of keys and of scrolling.
	Scripted bool `json:"scripted,omitempty"`
	// Scroll is how far down the page's scripts have scrolled it, if they have.
	Scroll *int `json:"scroll,omitempty"`
	// Told is what became of an event that the page's scripts heard of, and how
	// long it took, for a developer to read.
	Told string `json:"told,omitempty"`
}

// MaxTold is more than that text takes up.
const MaxTold = 500

// MaxChanged is the most areas that a frame lists for a layer.
const MaxChanged = 16

// RendererStartup describes the handshake for the renderer selected for a
// navigation. Only the supervisor supplies it, never the page renderer.
type RendererStartup struct {
	EngineProtocol   string `json:"engineProtocol"`
	RendererProtocol string `json:"rendererProtocol,omitempty"`
	Failure          string `json:"failure,omitempty"`
}

type Event struct {
	LayoutBytes     int64            `json:"layoutBytes,omitempty"`
	LayoutBudget    int64            `json:"layoutBudget,omitempty"`
	ReloadLayout    string           `json:"reloadLayout,omitempty"` // Supervisor only.
	LibraryStats    *LibraryStats    `json:"libraryStats,omitempty"`
	RendererStartup *RendererStartup `json:"rendererStartup,omitempty"`

	Motion            *Motion       `json:"motion,omitempty"`
	Backdrop          bool          `json:"backdrop,omitempty"`
	ReuseDocumentFrom int64         `json:"reuseDocumentFrom,omitempty"`
	StableScroll      *[2]int       `json:"stableScroll,omitempty"`
	ScrollDependent   bool          `json:"scrollDependent,omitempty"`
	Feed              *content.Feed `json:"feed,omitempty"`
	FeedURL           string        `json:"feedURL,omitempty"`
	Formats           []string      `json:"formats,omitempty"`
	SelectedFormat    string        `json:"selectedFormat,omitempty"`
	PreferredFormat   string        `json:"preferredFormat,omitempty"`

	JavaScriptDisabled bool `json:"javaScriptDisabled,omitempty"`

	ImageRegions  []image.Rectangle `json:"imageRegions,omitempty"`
	Scrollers     []Scroller        `json:"scrollers,omitempty"`
	CookieChanges []StoredCookie    `json:"cookieChanges,omitempty"`

	ResourcesPending bool         `json:"resourcesPending,omitempty"`
	TileControls     bool         `json:"tileControls,omitempty"`
	CookieOutcome    string       `json:"cookieOutcome,omitempty"`
	FromForm         bool         `json:"fromForm,omitempty"`
	Forms            []Form       `json:"forms,omitempty"`
	Controls         []Control    `json:"controls,omitempty"`
	Completed        int          `json:"completed,omitempty"`
	Exchange         *RequestInfo `json:"exchange,omitempty"`
	ConsoleLine      *SourceView  `json:"consoleLine,omitempty"`
	Prefetch         *Prefetch    `json:"prefetch,omitempty"`
	Scheduling       string       `json:"scheduling,omitempty"`
	Geometry         string       `json:"geometry,omitempty"`
	Tile             *TileInfo    `json:"tile,omitempty"`
	Code             string       `json:"code,omitempty"`
	RequestID        int64        `json:"requestID,omitempty"`
	LayoutID         int64        `json:"layoutID,omitempty"`
	Grid             *TileGrid    `json:"grid,omitempty"`
	Background       *[4]uint8    `json:"background,omitempty"`
	DocumentWidth    int          `json:"documentWidth,omitempty"`
	Zoom             float64      `json:"zoom,omitempty"`
	FixedLayers      bool         `json:"fixedLayers,omitempty"`
	Bands            []StickyBand `json:"bands,omitempty"`
	Sticky           *StickyRange `json:"sticky,omitempty"`
	FixedLayer       *Event       `json:"fixedLayer,omitempty"`
	Layer            string       `json:"layer,omitempty"`
	Stats            *TileStats   `json:"stats,omitempty"`

	Timing         *Timing              `json:"timing,omitempty"`
	Target         int                  `json:"target"`
	Top            int                  `json:"top"`
	DocumentHeight int                  `json:"documentHeight"`
	Width          int                  `json:"width"`
	Height         int                  `json:"height"`
	Back           bool                 `json:"back"`
	Forward        bool                 `json:"forward"`
	Certificate    *content.Certificate `json:"certificate,omitempty"`
	Runs           []Run                `json:"runs,omitempty"`
	Links          []Run                `json:"links,omitempty"`
	Cursors        []Run                `json:"cursors,omitempty"` // the last one at a point wins

	URL   string `json:"url"`
	Title string `json:"title"`
	Type  string `json:"type"`
	Text  string `json:"text,omitempty"`
	Bytes int    `json:"bytes,omitempty"`
	Size  int64  `json:"size,omitempty"` // the declared length of an offered download
	Scale int    `json:"scale,omitempty"`
}

type Timing struct {
	Queue    time.Duration `json:"queue,omitempty"`
	Fetch    time.Duration `json:"fetch"`
	Parse    time.Duration `json:"parse"`
	Prepare  time.Duration `json:"prepare"`
	Layout   time.Duration `json:"layout"`
	Paint    time.Duration `json:"paint"`
	Geometry time.Duration `json:"geometry"`
}

// Run is a piece of text, a link with its address or an area with the name of
// its cursor. Links with the same group are parts of one. Text with the same
// group is selected as a whole.
type Run struct {
	Paragraph bool  `json:"paragraph,omitempty"` // first text in a new block
	Group     int   `json:"group,omitempty"`
	Joined    bool  `json:"joined,omitempty"` // text that follows other text with no space between them
	RTL       bool  `json:"rtl,omitempty"`    // text that runs right to left, with Ends that go down
	Inert     bool  `json:"inert,omitempty"`  // text that can't be selected, or a link that ignores the mouse
	Ends      []int `json:"ends,omitempty"`
	Bounds    image.Rectangle
	Text      string
}

type Prefetch struct {
	MaxInFlight   int          `json:"maxInFlight"`
	RetainedBytes int          `json:"retainedBytes"`
	FlightBytes   int          `json:"flightBytes"`
	IdleMS        int          `json:"idleMS"`
	SampleHz      int          `json:"sampleHz"`
	Bands         []ScrollBand `json:"bands"`
}

// Above is an exclusive speed threshold in CSS pixels per second.
// The first band also applies while stationary.
type ScrollBand struct {
	Above float64 `json:"above"`
	Rows  int     `json:"rows"`
	Bytes int     `json:"bytes"`
}

type TileGrid struct {
	TileSize int `json:"tileSize"`
	Columns  int `json:"columns"`
	Rows     int `json:"rows"`
}

type TileInfo struct {
	TileSize int             `json:"tileSize"`
	Column   int             `json:"column"`
	Row      int             `json:"row"`
	CSS      image.Rectangle `json:"css"`
	Pixels   image.Rectangle `json:"pixels"`
	Opaque   bool            `json:"opaque"`
}

type TileStats struct {
	Painted           int64 `json:"painted"`
	CancelledQueued   int64 `json:"cancelledQueued"`
	Interrupted       int64 `json:"interrupted"`
	Discarded         int64 `json:"discarded"`
	PeakReservedBytes int   `json:"peakReservedBytes"`
}

type SourceView struct {
	MediaReady bool         `json:"mediaReady,omitempty"`
	Text       string       `json:"text"`
	Spans      []SourceSpan `json:"spans"`
}

type SourceSpan struct {
	Start  int    `json:"start"`
	Length int    `json:"length"`
	Kind   string `json:"kind"`
}

type TreeNode struct {
	Parent  int          `json:"parent"`
	Label   string       `json:"label"`
	Element bool         `json:"element"`
	Spans   []SourceSpan `json:"spans,omitempty"`
}

type BoxModel struct {
	Content image.Rectangle `json:"content"`
	Padding image.Rectangle `json:"padding"`
	Margin  image.Rectangle `json:"margin"`
}

type ElementBox struct {
	Model  *BoxModel       `json:"model,omitempty"`
	Fixed  bool            `json:"fixed,omitempty"`
	Node   int             `json:"node"`
	Bounds image.Rectangle `json:"bounds"`
}

func (r Request) ValidViewport() bool {
	return r.PreviousTop >= 0 && r.PreviousTop <= 1<<30 && r.Generation >= 0 && r.Width >= 1 && r.Width <= 16384 && r.Scale >= 1 && r.Scale <= 4 && r.Zoom >= 0.5 && r.Zoom <= 4 && r.Top >= 0 && r.Top <= 1<<30 && r.Viewport >= 0 && r.Viewport <= 1<<20
}
