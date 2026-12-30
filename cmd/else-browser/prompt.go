package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/render/text"
)

const commands = "open HOST | link number | back | forward | reload | help | quit"

func prompt(in io.Reader, out, status io.Writer, session *session.Session, opts options) error {
	scanner := bufio.NewScanner(in)
	fmt.Fprintln(status, commands)
	ctx := context.Background()
	initial := opts.address
	for {
		var err error
		if initial != "" {
			_, err = openPage(session, initial, opts.verbose)
			initial = ""
		} else {
			fmt.Fprint(status, "else> ")
			if !scanner.Scan() {
				return scanner.Err()
			}
			line := strings.TrimSpace(scanner.Text())
			switch line {
			case "":
				continue
			case "quit", "q":
				return nil
			case "help", "?":
				fmt.Fprintln(status, commands)
				continue
			case "back", "b":
				err = session.Back(ctx)
			case "forward", "f":
				err = session.Forward(ctx)
			case "reload", "r":
				err = session.Reload(ctx)
			default:
				if n, e := strconv.Atoi(line); e == nil {
					page := session.Page()
					if page == nil || n < 1 {
						err = fmt.Errorf("no such link")
					} else if link, ok := numberedLink(page.Body, &n); ok {
						err = session.Follow(ctx, link)
					} else {
						err = fmt.Errorf("no such link")
					}
				} else if address, ok := strings.CutPrefix(line, "open "); ok {
					_, err = openPage(session, strings.TrimSpace(address), opts.verbose)
				} else {
					fmt.Fprintln(status, commands)
					continue
				}
			}
		}
		if err != nil {
			fmt.Fprintln(status, text.Diagnostic(err.Error()))
			continue
		}
		page := session.Page()
		if page != nil {
			fmt.Fprintln(status, text.Diagnostic(page.URL.Redacted()))
			if err := renderPage(out, page, opts); err != nil {
				return err
			}
		}
	}
}

// Match the renderer's document order, including nested lists.
func numberedLink(blocks []document.Block, n *int) (document.Link, bool) {
	for _, b := range blocks {
		if *n <= len(b.Links) {
			return b.Links[*n-1], true
		}
		*n -= len(b.Links)
		for _, item := range b.Items {
			if link, ok := numberedLink(item.Blocks, n); ok {
				return link, true
			}
		}
	}
	return document.Link{}, false
}
