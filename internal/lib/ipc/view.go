package ipc

// View identifies the settings used to build a static page. Scroll offsets
// and pixel-only updates are applied by the renderer on each request.
type View struct {
	Width, Height, Scale           int
	Zoom                           float64
	Fixed, Backdrop, Sticky, Bands bool
	Staged, Motion, Reduced        bool
	NoScript, Cookies              bool
	CookieOptOut                   bool
	CookiePause                    string
}

func (r Request) View() View {
	if !r.Native || r.Format != "" || r.Submission != nil {
		return View{}
	}
	return View{
		Width: r.Width, Height: r.Viewport, Scale: r.Scale, Zoom: r.Zoom,
		Fixed: r.FixedLayers, Backdrop: r.BackdropLayers, Sticky: r.StickyLayers, Bands: r.StickyBands,
		Staged: r.Staged, Motion: r.Motion, Reduced: r.ReducedMotion,
		NoScript: r.DisableJavaScript, Cookies: r.Cookies,
		CookieOptOut: r.CookieOptOut, CookiePause: r.CookiePause,
	}
}
