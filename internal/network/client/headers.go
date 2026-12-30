package client

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"golang.org/x/net/http/httpguts"
)

// net/http checks the wire format. Apply the same basic field rules to
// replayed responses, trailers and merged cache metadata. Never quote remote
// names or values in errors.
func checkFields(h http.Header) error {
	left := MaxResponseHeaderBytes
	var noncanonical []string
	for name, values := range h {
		if !httpguts.ValidHeaderFieldName(name) {
			return errors.New("invalid response header name")
		}
		key := http.CanonicalHeaderKey(name)
		if name != key {
			noncanonical = append(noncanonical, name)
		}
		for _, v := range values {
			left -= int64(len(name)) + int64(len(v)) + 4 // ": " and CRLF for each occurrence
			if left < 0 {
				return fmt.Errorf("server response headers exceeded %d bytes", MaxResponseHeaderBytes)
			}
			if !httpguts.ValidHeaderFieldValue(v) {
				return errors.New("invalid response header value")
			}
		}
		// Consumers use one value for these decisions. Allow identical repeats,
		// but never let order pick a destination, media type, filename or length.
		switch key {
		case "Content-Length", "Content-Type", "Content-Disposition", "Location":
			for i, v := range values {
				if i > 0 && v != values[0] {
					return errors.New("conflicting response headers")
				}
			}
			if len(values) > 0 && key == "Content-Length" {
				if _, err := strconv.ParseUint(values[0], 10, 63); err != nil {
					return errors.New("invalid response length")
				}
			}
		}
	}
	// Only synthetic or replayed responses need this. Rename after counting
	// so a new map key cannot be charged a second time during iteration.
	for _, name := range noncanonical {
		key := http.CanonicalHeaderKey(name)
		if _, exists := h[key]; exists {
			return errors.New("inconsistent response header names")
		}
		h[key] = h[name]
		delete(h, name)
	}
	return nil
}
