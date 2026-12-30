package engine

import (
	"context"
	"strings"

	"github.com/hajimehoshi/ekuma"
)

// Keep a bounded snapshot, never the cause object or its realm. Error objects
// created inside the VM can bypass the global constructors entirely.
type errorOrigin struct {
	constructor string
	cause       string
}

func traceError(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
	if len(args) < 2 || args[0].Type() != ekuma.TypeObject || args[1].Type() != ekuma.TypeString {
		return nil, nil
	}
	origin := errorOrigin{constructor: args[1].String()}
	if len(args) == 3 {
		cause := args[2]
		switch cause.Type() {
		case ekuma.TypeString:
			origin.cause = cause.String()
			if origin.cause == "" {
				origin.cause = "(empty string)"
			}
		case ekuma.TypeObject:
			// The constructor hook passes only actual Errors here. Use
			// Ekuma's snapshot so even a custom stack getter stays inert.
			origin.cause = (&ekuma.ScriptError{Value: cause}).Error()
			if inner, ok := cause.HostData().(errorOrigin); ok && inner.cause != "" {
				head, _, _ := strings.Cut(origin.cause, "\n")
				origin.cause = head + "\nCaused by: " + inner.cause
			}
		default:
			origin.cause = "(non-error cause omitted)"
		}
		if len(origin.cause) > 600 {
			origin.cause = strings.ToValidUTF8(origin.cause[:600-len("…")], "") + "…"
		}
	}
	args[0].SetHostData(origin)
	return nil, nil
}

// ExceptionDetails does not run page code. Keep causes above the original
// stack so long stacks cannot push them past the Console message limit.
func ExceptionDetails(v ekuma.Value) string {
	if v.Type() != ekuma.TypeObject {
		return "[Else] Thrown value"
	}
	origin, ok := v.HostData().(errorOrigin)
	if !ok {
		return "[Else] Runtime or untracked exception"
	}
	text := "[Else] Constructed via " + origin.constructor
	if origin.cause != "" {
		text += "\nCaused by: " + origin.cause
	}
	return text
}
