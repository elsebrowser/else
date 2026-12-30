package engine

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

func TestForeignPictureOnCanvas(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	img.Set(1, 0, color.RGBA{B: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	foreign := &content.Document{MediaType: "image/png", Body: buf.Bytes()}
	own, shared := *foreign, *foreign
	own.Readable, shared.Shared = true, true
	window := protocol.Window{URL: "https://example.org/", Base: "https://example.org/", Frames: 8, Width: 100, Height: 100,
		Images: map[string]image.Point{"foreign.png": {X: 2, Y: 1}, "own.png": {X: 2, Y: 1}, "shared.png": {X: 2, Y: 1}},
		CanvasSources: protocol.CanvasSources{
			"foreign.png": foreign, "own.png": &own, "shared.png": &shared,
		}}
	doc, err := html.Parse(strings.NewReader(`<img id=foreign src=foreign.png><img id=own src=own.png><img id=plain src=shared.png><img id=shared crossorigin src=shared.png>`))
	if err != nil {
		t.Fatal(err)
	}
	err = runInline(t, []string{`
 onload = async () => {
  const make = source => {
    const c=document.createElement("canvas"); c.width=2; c.height=1;
    if (source) c.getContext("2d").drawImage(source,0,0);
    return c;
  };
  const el = id => document.getElementById(id);
  const refused = (name,f) => {
    try { f(); } catch(e) { if (e.name==="SecurityError") return; throw e; }
    throw Error("read "+name);
  };
  const closed = (name,c) => {
    refused(name+" pixels",() => c.getContext("2d").getImageData(0,0,1,1));
    refused(name+" URL",() => c.toDataURL());
    refused(name+" blob",() => c.toBlob(() => {}));
  };
  const open = (name,c,want) => {
    const got = String(c.getContext("2d").getImageData(0,0,2,1).data);
    if (got!==want) throw Error(name+": "+got);
    c.toDataURL();
  };
  const pixels = "255,0,0,255,0,0,255,255";
  open("own",make(el("own")),pixels);
  open("shared",make(el("shared")),pixels);
  closed("foreign",make(el("foreign")));
  closed("not asked for",make(el("plain")));
  // What is drawn from such a canvas can't be read either.
  closed("copy",make(make(el("foreign"))));
  closed("bitmap",make(await createImageBitmap(el("foreign"))));
  const off = new OffscreenCanvas(2,1);
  off.getContext("2d").drawImage(el("foreign"),0,0);
  refused("offscreen",() => off.getContext("2d").getImageData(0,0,1,1));
  const moved = structuredClone(off.transferToImageBitmap());
  closed("clone",make(moved));
  const shown = document.createElement("canvas");
  shown.getContext("bitmaprenderer").transferFromImageBitmap(await createImageBitmap(el("foreign")));
  refused("renderer",() => shown.toDataURL());
  const tiled = make(); let ctx = tiled.getContext("2d");
  ctx.fillStyle = ctx.createPattern(el("foreign"),"repeat");
  ctx.fillRect(0,0,1,1);
  closed("pattern",tiled);
  const wide = document.createElement("canvas"); wide.width=5; wide.height=2;
  ctx = wide.getContext("2d");
  const pattern = ctx.createPattern(el("own"),"repeat-x");
  pattern.setTransform({e:1});
  ctx.fillStyle = pattern; ctx.fillRect(0,0,5,2);
  const row = y => String(ctx.getImageData(0,y,5,1).data);
  const red="255,0,0,255", blue="0,0,255,255";
  if (row(0)!==[blue,red,blue,red,blue].join() || row(1)!==Array(20).fill(0).join()) throw Error(row(0)+" / "+row(1));
  document.body.id = "done";
 };`}, doc, window)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if html.Render(&out, doc); !strings.Contains(out.String(), `id="done"`) {
		t.Fatal("the script did not finish")
	}
}

func TestFileReader(t *testing.T) {
	const js = `
 const seen = [], reader = new FileReader();
 for (const type of ["loadstart","load","loadend"]) reader["on"+type] = () => seen.push(type);
 reader.addEventListener("loadend",() => {
    console.log(reader.result, reader.readyState===FileReader.DONE, seen.join());
    const text = new FileReader();
    text.onload = () => console.log(text.result);
    text.readAsText(new Blob(["h\u00e9"]));
 });
 reader.readAsDataURL(new Blob(["h\u00e9"],{type:"text/plain"}));`
	var logs []string
	_, err := Start(t.Context(), protocol.Inline([]string{js}), nil, protocol.Window{URL: "https://example.org/", FetchLimit: 4}, func(e error) { t.Error(e) }, func(n protocol.Note) { logs = append(logs, n.Text) }, func(protocol.FetchRequest) *content.FetchResponse { return nil })
	if err != nil || !slices.Equal(logs, []string{"data:text/plain;base64,aMOp true loadstart,load,loadend", "h\u00e9"}) {
		t.Fatal(err, logs)
	}
}
