// Executed by DevTools after capture. Lists the border box of every rendered
// element in page coordinates, named by its path of child indexes.
(() => {
  const out = [];
  const visit = (el, path) => {
    const css = getComputedStyle(el), rects = el.getClientRects();
    if (rects.length) {
      const r = el.getBoundingClientRect();
      out.push({path, x: r.left + scrollX, y: r.top + scrollY, w: r.width, h: r.height,
        display: css.display, position: css.position, float: css.float, lines: rects.length});
    }
    if (el.localName === "svg") return;
    let i = 0;
    for (const child of el.children) visit(child, path + "/" + child.localName + i++);
  };
  visit(document.documentElement, "html");
  return out;
})()
