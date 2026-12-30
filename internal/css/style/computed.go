package style

import (
	"image/color"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/style/grid"
	"github.com/elsebrowser/else/internal/css/style/variable"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
)

type Display uint8

const (
	Inline Display = iota
	Block
	Flex
	InlineBlock
	InlineFlex
	Grid
	InlineGrid
	None
)

// ItemsInside reports whether the children of a box are flex or grid items.
func (d Display) ItemsInside() bool {
	return d == Flex || d == InlineFlex || d == Grid || d == InlineGrid
}

type Whitespace uint8

const (
	Normal Whitespace = iota
	Pre
	PreWrap
	PreLine
	Discard
)

type Inherited struct {
	linkColours     *[3]color.RGBA      // body link, vlink and alink
	lineFont        *typography.WebFont // see LineStyle; nil for the font of the text
	lineWeight      int
	sizeKeyword     int8 // font-size as a keyword, 1 for xx-small to 8 for xxx-large, or 0
	sizeFixed       bool // font-size is a length that no font is the measure of
	fixedFamily     bool // font-family is monospace and nothing else
	CollapseBorders bool
	// Zoom is that of the zoom property and what it is inside, or 0 for none.
	Zoom            float64
	CaptionBottom   bool
	EmptyHidden     bool    // empty-cells: hide
	Unturned        bool    // image-orientation: none
	ImageResolution float64 // explicit raster density in dots per CSS pixel
	Pixelated       bool    // image-rendering: pixelated or crisp-edges
	BorderSpacing   [2]Length
	TextTransform   string
	TextIndent      Offset
	// EmphasisMark is drawn over each character, or under it, by text-emphasis.
	EmphasisMark     string
	EmphasisStyle    string      // text-emphasis-style as scripts read it, or "" for none
	EmphasisColour   *color.RGBA // or nil for that of the text
	EmphasisUnder    bool
	EmphasisLeft     bool // in vertical text, where it is otherwise on the right
	emphasisPosition string
	WrapStyle        string // text-wrap-style: pretty, or stable, which wraps as auto does
	// IndentHanging indents every line but the first of each paragraph, and
	// IndentEachLine the line after each forced break as well as the first.
	IndentHanging, IndentEachLine bool
	TabLength                     float64 // a tab-size given as a length, in pixels
	TextShadows                   []Shadow
	TextStrokeColour              *color.RGBA
	TextStrokeWidth               Length
	TextFill                      *color.RGBA // -webkit-text-fill-color, unless it is that of the text
	Quotes                        string      // or "" for those of the language
	listTree                      *html.Node  // scope of the inherited list-style-type declaration
	ListStyle                     string      // list-style-type, or "" for a disc
	ListInside                    bool        // list-style-position: inside
	ListImage                     ImageSource
	Invisible                     bool
	Collapsed                     bool    // visibility: collapse, which takes out a table row
	Weight                        int     // to the nearest whole one, for fonts
	exactWeight                   float64 // as font-weight gives it, or 0 for Weight
	TabSize                       float64
	Families                      string
	variants                      [6]string // in the order of shorthand.VariantNames, empty for normal
	paletteName                   string    // font-palette, or empty for normal
	palettes                      string    // for a named palette, that of each family with one
	featureText                   string    // font-feature-settings
	synthesisStyle                string    // font-synthesis-style, empty for auto
	plainOptical                  bool      // font-optical-sizing is none
	oblique                       string    // font-style, when it is oblique
	slope                         float64   // the degrees that font-style asks for
	vars                          *variable.Scope
	Line                          Length
	Align                         string
	markup                        bool // Align is from the HTML, so it moves blocks too, and tables don't take it on
	RTL                           bool // direction: rtl
	typography.Style
	Colour                color.RGBA
	accent                *color.RGBA
	writtenColour         color.NRGBA   // for scripts, where Colour is still this one
	spacedColour          colour.Colour // and in the space it was written in
	Dark                  bool          // color-scheme allows only dark, which light-dark() follows
	FrameDark             bool          // whether the page of a frame prefers dark, which is what its own page does where no scheme is set
	Space                 Whitespace
	OverflowWrap          string
	WordBreak             string  // empty for normal
	LineBreak             string  // empty for auto
	Hyphens               string  // empty for manual
	HyphenLimits          [3]int  // word, prefix and suffix minima, zero for auto
	HyphenMark            string  // the string of hyphenate-character, empty for auto
	Autospace             string  // text-autospace, empty for normal
	AutospaceSize         float64 // text-autospace-size, in ems
	SpacingTrim           string  // text-spacing-trim, empty for normal
	WordSpace             string  // word-space-transform: space or ideographic-space, or empty for none
	Language              string  // from the lang attribute
	matchLast             bool
	TextJustify           string     // empty means auto
	AlignLast             string     // text-align-last, empty for auto
	BreakSpaces           bool       // white-space: break-spaces, with PreWrap
	Lines                 []TextLine // the lines on the text, in the order they are drawn
	relativeLetterSpacing *Offset
	relativeWordSpacing   *Offset
	UnderlineOffset       Offset // text-underline-offset
	UnderlineFrom         string // text-underline-position: under, from-font, or empty for auto
	UnderlineSide         string // left or right, for vertical text
	RubyUnder             bool   // ruby-position puts annotations below what they are for
	VerticalRL, BottomUp  bool
	SidewaysMode          bool  // writing-mode: sideways-rl or sideways-lr
	SidewaysText          bool  // text-orientation: sideways
	UprightText           bool  // text-orientation: upright
	Combine               uint8 // text-combine-upright: 1 for all, 2–4 for digits
	// Physical is set by layout once RTL and the flex axes of a vertical box
	// stand for those of the page, and not of its writing mode.
	Physical         bool
	InlineUp         bool // Original inline progression after mapping vertical flex axes.
	Sideways         bool // writing-mode has a vertical inline axis
	scrollbarColor   string
	SkipSpaces       string    // empty means start end
	SkipInk          string    // text-decoration-skip-ink: none or all, or empty for auto
	DominantBaseline string    // default alignment of inline children, empty for auto
	TextEdge         [2]string // text-box-edge above and below: cap, ex or alphabetic, or empty for text
	Balance, NoWrap  bool
	Cursor           string // the keyword, or empty for auto
	Untouchable      bool   // pointer-events: none
	PointerOn        string // the other values of it, for what is in an SVG
	UserSelect       string // none or all, or empty for text and auto
	Orphans, Widows  int    // the fewest lines left before and after a break
}

// Fill is the colour of the letters.
func (c *Inherited) Fill() color.RGBA {
	if c.TextFill != nil {
		return *c.TextFill
	}
	return c.Colour
}

type Computed struct {
	BorderImage                              *BorderImage
	blockRTL                                 bool            // Direction of the nearest block ancestor for logical floats and clearance.
	Content                                  string          // as specified, for what a script reads back
	Marker                                   *html.Node      // of a list item, unless it is a plain shape
	Bullet                                   string          // the shape beside a list item: disc, circle or square
	Picture                                  ImageSource     // the only item of content
	Drawn                                    *paint.Gradient // in place of an element's contents, from content
	WillChange                               string          // as specified
	playing                                  []string        // what its animations set
	promised                                 promises        // what will-change does to the element already
	canvas                                   bool            // it is the root element, whose filters apply to the whole canvas
	Translate, Rotate, Scale                 string          // as computed
	OriginZ                                  float64
	Preserve3D                               bool
	OneSided                                 bool    // backface-visibility: hidden
	Perspective                              float64 // how far the viewer is, or zero if there is none
	unmoved                                  bool    // it is on a line, where nothing can be transformed
	PerspectiveOrigin                        *[2]paint.Extent
	Origin                                   *[2]paint.Extent // of the transform, or nil for the centre
	TransformBox                             string           // transform-box, or empty for the usual one
	Untransformed                            bool             // transform is set to none
	list                                     *Transform       // the transform property by itself
	declared                                 *declared        // for scripts to read
	timelineTrees                            map[string][]*html.Node
	motion                                   map[string][]string // its animation lists, which what is in it can inherit
	Fade                                     float64             // how far opacity is below one
	Blend                                    string              // mix-blend-mode, or empty for normal
	Bidi                                     string              // unicode-bidi, or empty for normal
	ScrollbarWidth                           string
	Resize                                   string // both, horizontal or vertical, or empty for none
	TrimStart, TrimEnd                       bool   // text-box-trim
	Outline                                  Outline
	FieldContent                             bool
	NoAppearance                             bool
	BaseSelect                               bool
	usualLook                                bool // of a button, menu, text area or text field, until the page sets a background or a border
	SelfScrollTimeline                       bool
	ContainerNames                           string
	unboxed                                  [2]*Computed // the styles of ::before and ::after that have no box
	SizeContainer, BlockContainer            bool
	QueryPaddingBasis                        float64
	QueryFloatBands                          int
	AnchorContainer                          bool // for anchored()
	StateContainer                           bool // for scroll-state()
	fontMeasure                              *fontMeasure
	BlendModes                               []string
	Backgrounds                              Backgrounds
	Mask                                     *Mask
	MarkerInside                             bool // it starts the first line
	DisplaySet                               bool // the page gave a display, which may stop a table being one
	Display                                  Display
	display                                  uint8 // the computed value, by its place in displays
	RunIn                                    bool  // it goes at the start of the block after it
	Removed                                  bool  // display-visibility: none
	itemsInside, rubyInside                  bool  // what is in it is a flex or grid item, or is in a ruby
	TableFixed                               bool  // table-layout: fixed
	Contents, Table, TableCell, TableCaption bool
	TablePart                                string  // row, group or column, from the display type
	BaselineShift                            string  // keyword shift, empty for a distance
	InitialSize, InitialSink                 float64 // initial-letter in lines
	BaselineSource                           string  // first or last, empty for auto
	Vertical                                 string  // vertical-align as a keyword
	Underline, Overline, LineThrough         bool    // text-decoration-line
	decorationInset                          *[2]Length
	thickness                                Thickness // text-decoration-thickness
	lineStyle                                string    // text-decoration-style, or empty for solid
	lineColour                               string    // text-decoration-color as written, or empty for the text's own
	counters                                 [3]string // counter-reset, counter-increment and counter-set
	currentBackground                        string    // a background colour written with currentcolor
	specifiedColour                          string    // empty when inherited
	Raise                                    float64   // vertical-align as a distance above the baseline
	DetailsContent                           *html.Node
	Before                                   *html.Node

	Behind       *html.Node // ::backdrop, for what is in the top layer
	Overlay      bool       // in the top layer, or on its way out of it
	After        *html.Node
	FirstLetter  *html.Node // on the text node that starts with it
	FirstLine    *Computed  // its colour replaces the block's own text colour
	OnFirstLine  *Computed  // an inline box's style where it is on a first line with a colour or font of its own
	ListMark     bool       // a marker with the symbol of a list-style-type, or the picture in one from list-style-image
	lineAbove    *Computed  // the ::first-line of a block that this one starts
	letter       *html.Node // the ::first-letter of the block
	readingFlow  string     // only scripts and the Tab key follow these
	readingOrder int
	FileButton   *Computed
	Placeholder  *Inherited // of a text field with ::placeholder rules
	Illustration *Illustration
	Placement
	FlexStyle
	grid.GridStyle
	viewport, viewportHeight int
	Box
	Backdrop             *paint.Backdrop
	Filters              []paint.Filter // nil for none, but empty if they change nothing
	SVGFill, SVGStroke   string
	SVGLine              map[string]string // stroke-width and the like, never changed in place
	TransitionBackground color.RGBA
	Background           color.RGBA
	writtenBackground    color.NRGBA
	spacedBackground     colour.Colour
	Inherited
}
type Map map[*html.Node]Computed
