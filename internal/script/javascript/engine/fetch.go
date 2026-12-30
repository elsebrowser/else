package engine

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"github.com/elsebrowser/else/internal/lib/content"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"slices"

	"github.com/elsebrowser/else/internal/script/protocol"

	"github.com/hajimehoshi/ekuma"
)

//go:embed fetch.js
var fetchAPI string

type pendingFetch struct {
	request protocol.FetchRequest
	value   ekuma.Value
	promise *ekuma.PromiseResolver
	realm   *realm
	page    string // the address of a worker or popup with its own policy, or empty
}
type heldResponse struct {
	pendingFetch
	result any
	until  string
}
type fetchQueue struct {
	parallel  bool
	warn      func(string)
	held      []heldResponse
	remaining int
	pending   []pendingFetch
}

// drop forgets the requests of a worker that has ended.
func (q *fetchQueue) drop(r *realm) {
	q.held = slices.DeleteFunc(q.held, func(p heldResponse) bool { return p.realm == r })
	q.pending = slices.DeleteFunc(q.pending, func(p pendingFetch) bool { return p.realm == r })
}

func (q *fetchQueue) install(ctx context.Context, r *realm, address string) error {
	vm := r.vm
	if r.parent == nil && !r.shared && !r.popup {
		address = ""
	}
	enqueue := vm.FuncOf("queueFetch", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		if q.remaining <= 0 {
			q.warn("Script request blocked. The page has reached its request limit.")
			return nil, nil
		}
		if len(args) != 8 || r.closed {
			return nil, nil
		}
		request := protocol.FetchRequest{TimeoutMS: uint32(args[6].Int()), URL: args[0].String(), Method: args[1].String(), Credentials: args[5].String(), Font: address == "" && args[7].Bool()}
		tooLarge := func() (any, error) {
			q.warn("Script request blocked. Its address, headers and body are over the limit of about 48 KiB.")
			return nil, nil
		}
		if json.Unmarshal([]byte(args[2].String()), &request.Headers) != nil {
			return nil, nil
		}
		if args[4].Int() > protocol.MaxFetchMessage {
			return tooLarge()
		}
		if size := args[4].Int(); size > 0 {
			request.Body = make([]byte, size)
			request.Body = request.Body[:ekuma.CopyBytesToGo(request.Body, args[3])]
		}
		if len(request.URL) > protocol.MaxFetchMessage {
			return tooLarge()
		}
		if r.popup {
			base, err := url.Parse(r.modules.base)
			if err != nil {
				return nil, nil
			}
			target, err := base.Parse(request.URL)
			if err != nil {
				return nil, nil
			}
			request.URL = target.String()
		}
		data, err := json.Marshal(request)
		if err != nil {
			return nil, nil
		}
		if len(data) > protocol.MaxFetchMessage {
			return tooLarge()
		}
		if address != "" && !r.allowsFetch(address, request.URL) {
			q.warn("Script request blocked by the worker or popup’s origin or content security policy.")
			return nil, nil
		}
		q.remaining--
		promise, resolver := vm.NewPromise()
		q.pending = append(q.pending, pendingFetch{request, promise, resolver, r, address})
		return promise, nil
	})
	if err := vm.Global().Set(ctx, "queueFetch", enqueue); err != nil {
		return err
	}
	// Only queued work can be interrupted. The host owns any active
	// transfer and returns synchronously before more page script runs.
	cancel := vm.FuncOf("cancelFetch", func(ctx context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		if len(args) == 1 {
			for i, p := range q.pending {
				if p.realm == r && p.value.Equal(args[0]) {
					q.pending = append(q.pending[:i], q.pending[i+1:]...)
					return nil, p.promise.Resolve(ctx, nil)
				}
			}
		}
		return nil, nil
	})
	if err := vm.Global().Set(ctx, "cancelFetch", cancel); err != nil {
		return err
	}
	return builtin(ctx, vm, "fetch.js", fetchAPI)
}

// Resolve runs pending Promise reactions on the VM goroutine. They may
// enqueue further work, including requests made after an await.
func (q *fetchQueue) drain(ctx context.Context, fetch protocol.Fetch) error {
	for len(q.pending) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		if q.parallel && len(q.pending) > 1 {
			batch := protocol.ReadBatch{}
			for _, p := range q.pending[:min(len(q.pending), protocol.MaxReadBatch)] {
				if !p.request.IsRead() {
					break
				}
				batch.Reads = append(batch.Reads, p.request)
			}
			for len(batch.Reads) > 1 {
				if data, err := json.Marshal(batch); err == nil && len(data) <= protocol.MaxFetchMessage {
					break
				}
				batch.Reads = batch.Reads[:len(batch.Reads)-1]
			}
			if n := len(batch.Reads); n > 1 {
				active := q.pending[:n]
				q.pending = q.pending[n:]
				fetch(protocol.FetchRequest{Batch: &batch})
				if len(batch.Results) != n {
					return errors.New("missing read results")
				}
				for _, result := range batch.Results {
					i := result.Index
					if i < 0 || i >= n || active[i].realm == nil {
						return errors.New("invalid read result")
					}
					next := active[i]
					active[i] = pendingFetch{}
					if !next.realm.closed {
						if err := q.resolve(ctx, next, result.Response); err != nil {
							return err
						}
					}
				}
				continue
			}
		}
		next := q.pending[0]
		q.pending[0] = pendingFetch{}
		q.pending = q.pending[1:]
		if err := q.resolve(ctx, next, fetch(next.request)); err != nil {
			return err
		}
	}
	return nil
}

func (q *fetchQueue) resolve(ctx context.Context, next pendingFetch, response *content.FetchResponse) error {
	if response != nil && next.page != "" && !next.realm.allowsFetch(next.page, response.URL) {
		q.warn("Script request blocked. The redirect destination failed the worker or popup’s policy checks.")
		response = nil
	} else if response == nil {
		q.warn("Script request failed or was blocked. Check the Network panel for details.")
	}
	var result any
	if response != nil {
		var body any
		if next.request.Method != "HEAD" && response.Status != 204 && response.Status != 205 && response.Status != 304 {
			body = next.realm.vm.NewArrayBuffer(response.Body)
		}
		headers := make([]any, 0, len(response.Headers))
		for _, pair := range response.Headers {
			headers = append(headers, []any{pair[0], pair[1]})
		}
		result = map[string]any{"headers": headers, "url": response.URL, "status": response.Status, "statusText": response.StatusText, "body": body}
	}
	if response != nil && response.WaitFor != "" {
		q.held = append(q.held, heldResponse{next, result, response.WaitFor})
		return nil
	}
	// Requests may carry a relative URL. The transport resolves it
	// against the document base before matching a fixture endpoint.
	for i := 0; i < len(q.held); {
		p := q.held[i]
		if response != nil && p.until == next.request.Method+" "+response.URL {
			q.held = slices.Delete(q.held, i, i+1)
			if err := p.promise.Resolve(ctx, p.result); err != nil {
				return err
			}
			continue
		}
		i++
	}
	return next.promise.Resolve(ctx, result)
}

//go:embed body.js
var bodyAPI string

func installBodies(ctx context.Context, vm *ekuma.Realm) error {
	parse := vm.FuncOf("parseMultipart", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		kind, params, err := mime.ParseMediaType(args[0].String())
		if err != nil || kind != "multipart/form-data" || params["boundary"] == "" {
			return nil, nil
		}
		data := make([]byte, args[2].Int())
		n := ekuma.CopyBytesToGo(data, args[1])
		// NextRawPart keeps all parts in memory and never creates temporary files.
		reader := multipart.NewReader(bytes.NewReader(data[:n]), params["boundary"])
		parts := []any{}
		for {
			part, err := reader.NextRawPart()
			if err == io.EOF {
				return parts, nil
			}
			if err != nil {
				return nil, nil
			}
			disposition, fields, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
			name, named := fields["name"]
			if err != nil || disposition != "form-data" || !named {
				return nil, nil
			}
			value, err := io.ReadAll(part)
			if err != nil {
				return nil, nil
			}
			var filename any
			if file, ok := fields["filename"]; ok {
				filename = file
			}
			parts = append(parts, []any{name, filename, part.Header.Get("Content-Type"), vm.NewArrayBuffer(value)})
		}
	})
	if err := vm.Global().Set(ctx, "parseMultipart", parse); err != nil {
		return err
	}
	return builtin(ctx, vm, "body.js", bodyAPI)
}
