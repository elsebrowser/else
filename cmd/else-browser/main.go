// Command else-browser fetches a page and renders it as text or a PNG.
package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/lib/version"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/text"
)

func main() {
	opts := parseFlags()
	c := client.New()
	if opts.interactive {
		if err := prompt(os.Stdin, os.Stdout, os.Stderr, newSession(c, opts), opts); err != nil {
			fmt.Fprintln(os.Stderr, text.Diagnostic(err.Error()))
			os.Exit(1)
		}
		return
	}
	page, err := fetch(c, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, text.Diagnostic(err.Error()))
		os.Exit(1)
	}
	if opts.png != "" {
		err = exportPNG(c, opts, page)
	} else {
		err = renderPage(os.Stdout, page, opts)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, text.Diagnostic(err.Error()))
		os.Exit(1)
	}
}

type options struct {
	columns                  int
	style                    bool
	address, png             string
	width, scale             int
	zoom                     float64
	verbose, js, interactive bool
}

func parseFlags() options {
	flags := flag.NewFlagSet("else-browser", flag.ContinueOnError)
	// Parse errors can echo untrusted arguments. Print them ourselves.
	flags.SetOutput(io.Discard)
	var opts options
	flags.IntVar(&opts.columns, "columns", 0, "terminal columns (default 80 with -i, unwrapped otherwise)")
	flags.BoolVar(&opts.style, "style", false, "use ANSI bold for titles and headings")
	flags.BoolVar(&opts.interactive, "i", false, "browse interactively with an optional starting address")
	flags.BoolVar(&opts.js, "js", false, "run experimental JavaScript on trusted pages (requires else-js)")
	flags.StringVar(&opts.png, "png", "", "write a full-page PNG to this file")
	flags.IntVar(&opts.width, "width", 800, "PNG layout width in CSS pixels")
	flags.Float64Var(&opts.zoom, "zoom", 1, "PNG layout zoom factor (1 to 4)")
	flags.IntVar(&opts.scale, "scale", 1, "PNG pixels per CSS pixel (1 to 4)")
	flags.BoolVar(&opts.verbose, "v", false, "show connection and response details on stderr")
	flags.BoolVar(&opts.verbose, "verbose", false, "same as -v (also --verbose)")
	showVersion := flags.Bool("version", false, "print the version and exit")
	flags.Usage = func() {}
	usage := func() {
		flags.SetOutput(os.Stderr)
		fmt.Fprintln(os.Stderr, "Usage: else-browser [options] hostname")
		flags.PrintDefaults()
	}
	if err := flags.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			usage()
			os.Exit(0)
		}
		fmt.Fprintln(os.Stderr, text.Diagnostic(err.Error()))
		usage()
		os.Exit(2)
	}
	if *showVersion {
		fmt.Println("else-browser", version.Number)
		os.Exit(0)
	}
	if flags.NArg() > 1 || (!opts.interactive && flags.NArg() == 0) || (opts.interactive && opts.png != "") {
		usage()
		os.Exit(2)
	}
	if !(opts.zoom >= 1 && opts.zoom <= 4) {
		fmt.Fprintln(os.Stderr, "zoom must be 1–4")
		os.Exit(2)
	}
	if opts.width < 1 || opts.width > 16384 || opts.scale < 1 || opts.scale > 4 {
		fmt.Fprintln(os.Stderr, "width must be 1–16384 and scale must be 1–4")
		os.Exit(2)
	}
	if opts.columns < 0 || opts.columns > 16384 {
		fmt.Fprintln(os.Stderr, "columns must be 0–16384")
		os.Exit(2)
	}
	if opts.interactive && opts.columns == 0 {
		opts.columns = 80
	}
	opts.address = flags.Arg(0)
	return opts
}

func fetch(c *client.Client, opts options) (*document.Page, error) {
	return openPage(newSession(c, opts), opts.address, opts.verbose)
}

func newSession(c *client.Client, opts options) *session.Session {
	if opts.verbose {
		c.OnResponse = func(resp *http.Response) {
			fmt.Fprintf(os.Stderr, "%s %s %s\n", resp.Request.Method, resp.Proto, client.ResponseStatus(resp))
			if resp.TLS != nil {
				fmt.Fprintf(os.Stderr, "%s  %s\n", tls.VersionName(resp.TLS.Version), tls.CipherSuiteName(resp.TLS.CipherSuite))
			} else {
				fmt.Fprintln(os.Stderr, "TLS: none (loopback)")
			}
		}
	}
	session := session.New(c)
	if opts.js {
		session.SetViewport(opts.width, 0)
		session.EnableJavaScript(func(err error) { fmt.Fprintln(os.Stderr, text.Diagnostic(err.Error())) })
	}
	return session
}

func openPage(session *session.Session, address string, verbose bool) (*document.Page, error) {
	start := time.Now()
	err := session.Open(context.Background(), address)
	page := session.Page()
	if verbose {
		if err == nil && page != nil && page.MediaType != "" {
			fmt.Fprintf(os.Stderr, "%s  %d bytes\n", page.MediaType, page.BodyBytes)
		}
		fmt.Fprintf(os.Stderr, "Fetch time: %s (including parsing)\n", time.Since(start).Round(time.Microsecond))
	}
	return page, err
}

func render(w io.Writer, page *document.Page) error {
	return renderPage(w, page, options{})
}

func renderPage(w io.Writer, page *document.Page, opts options) error {
	var output string
	if opts.columns > 0 || opts.style {
		output = text.Terminal(*page, opts.columns, opts.style)
	} else {
		output = text.Render(*page)
	}
	if output == "" {
		return nil
	}
	if output[len(output)-1] != '\n' {
		output += "\n"
	}
	if len(output) > text.MaxOutputBytes {
		return fmt.Errorf("rendered text exceeds %d bytes", text.MaxOutputBytes)
	}
	_, err := io.WriteString(w, output)
	return err
}
