// Executed by DevTools after capture. Page scripts stay disabled. Range
// measurements do not insert elements or disturb line wrapping.
(() => {
  const words = [], nodes = [], ids = new Map();
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  const ctx = document.createElement("canvas").getContext("2d");
  const range = document.createRange();
  let n, budget = 40000;
  while ((n = walker.nextNode()) && words.length < 1500 && budget > 0) {
    const el = n.parentElement;
    if (!el || !n.length || !el.getClientRects().length) continue;
    const css = getComputedStyle(el);
    if (css.fontFamily.length > 1024 || css.visibility !== "visible" || css.opacity === "0") continue;
    const rect = el.getBoundingClientRect();
    if (rect.bottom <= 0 || rect.top >= innerHeight || rect.right <= 0 || rect.left >= innerWidth) continue;
    ctx.font = css.fontStyle + " " + css.fontWeight + " " + css.fontSize + " " + css.fontFamily;
    const m = ctx.measureText("Hg");
    for (const match of n.data.matchAll(/\S+/gu)) {
      if (--budget < 0 || words.length >= 1500) break;
      if (match[0].length > 512) continue;
      range.setStart(n, match.index);
      range.setEnd(n, match.index + match[0].length);
      const boxes = range.getClientRects();
      if (boxes.length !== 1) continue;
      const b = boxes[0];
      if (!b.width || !b.height || b.bottom <= 0 || b.top >= innerHeight || b.right <= 0 || b.left >= innerWidth) continue;
      if (!ids.has(el)) ids.set(el, nodes.push(el));
      const text = css.textTransform === "uppercase" ? match[0].toUpperCase() :
                   css.textTransform === "lowercase" ? match[0].toLowerCase() : match[0];
      words.push({text, element: el.localName, group: ids.get(el), cssFamily: css.fontFamily,
        weight: Number(css.fontWeight), size: parseFloat(css.fontSize),
        lineHeight: parseFloat(css.lineHeight) || 0, letterSpacing: parseFloat(css.letterSpacing) || 0,
        x: b.left, y: b.top, width: b.width, height: b.height, baseline: b.top + m.fontBoundingBoxAscent});
    }
  }
  globalThis.__elseMeasuredNodes = nodes;
  return words;
})()
