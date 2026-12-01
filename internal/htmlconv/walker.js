// Collects the rendered page as a tree of raw boxes for htmlconv (tree.go turns them into
// create_tree nodes). Runs in the page through Runtime.evaluate; defines window.__h2t and keeps
// no state between calls other than the documents it has seen (for resource fetches).
//
// Box kinds ("t"): el (an element with its own box), text (a run of inline content), svg,
// img, iframe (a nested document, coordinates local to it), pseudo (::before/::after — its
// geometry is filled in by Go through DOM.getBoxModel). Coordinates are border boxes relative
// to the document's top-left; styles carry only the values that differ from the defaults.
(() => {
  const PROPS = [
    "display", "position", "flexDirection", "flexWrap", "justifyContent", "alignItems", "alignSelf",
    "alignContent", "flexGrow", "flexShrink", "flexBasis", "rowGap", "columnGap", "gridTemplateColumns",
    "gridTemplateRows", "paddingTop", "paddingRight", "paddingBottom", "paddingLeft", "marginTop",
    "marginRight", "marginBottom", "marginLeft", "borderTopWidth", "borderRightWidth", "borderBottomWidth",
    "borderLeftWidth", "borderTopColor", "borderRightColor", "borderBottomColor", "borderLeftColor",
    "borderTopStyle", "borderRightStyle", "borderBottomStyle", "borderLeftStyle", "borderTopLeftRadius",
    "borderTopRightRadius", "borderBottomRightRadius", "borderBottomLeftRadius", "backgroundColor",
    "backgroundImage", "backgroundSize", "backgroundPosition", "backgroundRepeat", "boxShadow", "opacity",
    "transform", "overflowX", "overflowY", "zIndex", "filter", "backdropFilter", "objectFit", "color",
    "fontFamily", "fontSize", "fontWeight", "fontStyle", "lineHeight", "letterSpacing", "textAlign",
    "textTransform", "textDecorationLine", "whiteSpace", "mixBlendMode",
  ];
  const DEFAULTS = {
    position: "static", flexDirection: "row", flexWrap: "nowrap", justifyContent: "normal", alignItems: "normal",
    alignSelf: "auto", alignContent: "normal", flexGrow: "0", flexShrink: "1", flexBasis: "auto", rowGap: "normal",
    columnGap: "normal", gridTemplateColumns: "none", gridTemplateRows: "none", backgroundColor: "rgba(0, 0, 0, 0)",
    backgroundImage: "none", backgroundSize: "auto", backgroundPosition: "0% 0%", backgroundRepeat: "repeat",
    boxShadow: "none", opacity: "1", transform: "none", overflowX: "visible", overflowY: "visible", zIndex: "auto",
    filter: "none", backdropFilter: "none", objectFit: "fill", fontStyle: "normal", letterSpacing: "normal",
    textAlign: "start", textTransform: "none", textDecorationLine: "none", whiteSpace: "normal", mixBlendMode: "normal",
  };
  for (const side of ["Top", "Right", "Bottom", "Left"]) {
    DEFAULTS["padding" + side] = "0px";
    DEFAULTS["margin" + side] = "0px";
    DEFAULTS["border" + side + "Width"] = "0px";
    DEFAULTS["border" + side + "Style"] = "none";
  }
  for (const c of ["TopLeft", "TopRight", "BottomRight", "BottomLeft"]) DEFAULTS["border" + c + "Radius"] = "0px";
  // Text styles a run carries (the rest belongs to the block).
  const RUN_PROPS = ["color", "fontFamily", "fontSize", "fontWeight", "fontStyle", "letterSpacing", "textTransform", "textDecorationLine", "lineHeight"];
  const SKIP_TAGS = new Set(["SCRIPT", "STYLE", "NOSCRIPT", "TEMPLATE", "HEAD", "META", "LINK", "TITLE"]);
  const SHAPES = new Set(["path", "circle", "rect", "ellipse", "line", "polyline", "polygon", "text", "tspan", "textPath"]);

  const r1 = (v) => Math.round(v * 100) / 100;
  const pick = (cs, props) => {
    const out = {};
    for (const p of props) {
      const v = cs[p];
      if (v !== undefined && v !== "" && DEFAULTS[p] !== v) out[p] = v;
    }
    return out;
  };

  let docs = [];
  let mark = 0;
  let pseudoMark = 0;

  // An element whose box is drawn: background, border, shadow or padding of its own.
  const hasVisualBox = (cs) =>
    cs.backgroundColor !== "rgba(0, 0, 0, 0)" ||
    cs.backgroundImage !== "none" ||
    cs.boxShadow !== "none" ||
    ["Top", "Right", "Bottom", "Left"].some((s) => cs["border" + s + "Style"] !== "none" && parseFloat(cs["border" + s + "Width"]) > 0);

  // Inline content: text, <br>, and inline elements without a box of their own.
  const isInline = (node, win) => {
    if (node.nodeType === 3) return true;
    if (node.nodeType !== 1) return false;
    if (node.tagName === "BR") return true;
    if (SKIP_TAGS.has(node.tagName)) return true;
    const cs = win.getComputedStyle(node);
    if (cs.display === "none") return true;
    if (cs.display !== "inline" && cs.display !== "contents") return false;
    if (node.namespaceURI === "http://www.w3.org/2000/svg" || node.tagName === "IMG" || node.tagName === "IFRAME") return false;
    if (hasVisualBox(cs) || cs.position === "absolute" || cs.position === "fixed") return false;
    for (const c of node.childNodes) if (!isInline(c, win)) return false;
    return true;
  };

  const collapse = (text, ws) => (ws.startsWith("pre") || ws === "break-spaces" ? text : text.replace(/[ \t\n\r\f]+/g, " "));

  // A run of inline nodes → one text box with style runs.
  const textBox = (nodes, win, blockEl) => {
    const doc = blockEl.ownerDocument;
    const runs = [];
    let text = "";
    const visit = (node) => {
      if (node.nodeType === 3) {
        const parent = node.parentElement;
        const cs = win.getComputedStyle(parent);
        if (cs.visibility === "hidden") return;
        let t = collapse(node.data, cs.whiteSpace);
        if (!cs.whiteSpace.startsWith("pre") && (text.endsWith(" ") || text.endsWith("\n") || text === "")) t = t.replace(/^ /, "");
        if (!t) return;
        if (!parent.hasAttribute("data-h2t")) parent.setAttribute("data-h2t", String(++mark));
        runs.push({ start: text.length, end: text.length + t.length, n: +parent.getAttribute("data-h2t"), s: pick(cs, RUN_PROPS) });
        text += t;
      } else if (node.nodeType === 1) {
        if (node.tagName === "BR") {
          text = text.replace(/ $/, "") + "\n";
          return;
        }
        if (SKIP_TAGS.has(node.tagName)) return;
        for (const c of node.childNodes) visit(c);
      }
    };
    for (const n of nodes) visit(n);
    // Trailing space of the run.
    const trimmed = text.replace(/[ ]+$/, "");
    if (!trimmed.trim()) return null;
    for (const r of runs) r.end = Math.min(r.end, trimmed.length);
    const range = doc.createRange();
    range.setStartBefore(nodes[0]);
    range.setEndAfter(nodes[nodes.length - 1]);
    const rects = Array.from(range.getClientRects()).filter((r) => r.width > 0 && r.height > 0);
    if (!rects.length) return null;
    let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    const tops = new Set();
    for (const r of rects) {
      x0 = Math.min(x0, r.left);
      y0 = Math.min(y0, r.top);
      x1 = Math.max(x1, r.right);
      y1 = Math.max(y1, r.bottom);
      tops.add(Math.round(r.bottom));
    }
    const sx = win.scrollX, sy = win.scrollY;
    const bcs = win.getComputedStyle(blockEl);
    return {
      t: "text", x: r1(x0 + sx), y: r1(y0 + sy), w: r1(x1 - x0), h: r1(y1 - y0),
      lines: lineCount(rects), text: trimmed, runs: runs.filter((r) => r.end > r.start),
      s: pick(bcs, ["textAlign", "lineHeight", "whiteSpace"]),
    };
  };

  // Lines of a text: rects whose vertical spans do not overlap belong to different lines.
  const lineCount = (rects) => {
    const lines = [];
    for (const r of rects) {
      const mid = (r.top + r.bottom) / 2;
      if (!lines.some((l) => mid > l.top && mid < l.bottom)) lines.push({ top: r.top, bottom: r.bottom });
    }
    return lines.length;
  };

  const rectOf = (el, win) => {
    const r = el.getBoundingClientRect();
    return { x: r1(r.left + win.scrollX), y: r1(r.top + win.scrollY), w: r1(r.width), h: r1(r.height) };
  };

  const label = (el) =>
    el.getAttribute("aria-label") || el.getAttribute("alt") || el.getAttribute("title") || "";

  // SVG markup with the computed paint written onto every shape (CSS classes and currentColor
  // do not survive outside the page) and <use> expanded.
  const svgMarkup = (svg, win) => {
    const clone = svg.cloneNode(true);
    const src = svg.querySelectorAll("*");
    const dst = clone.querySelectorAll("*");
    for (let i = 0; i < src.length; i++) {
      const tag = src[i].tagName;
      if (!SHAPES.has(tag) && tag !== "g" && tag !== "use") continue;
      const cs = win.getComputedStyle(src[i]);
      if (cs.display === "none") {
        dst[i].setAttribute("display", "none");
        continue;
      }
      if (SHAPES.has(tag) || tag === "use") {
        dst[i].setAttribute("fill", cs.fill);
        dst[i].setAttribute("stroke", cs.stroke);
        if (cs.stroke !== "none") dst[i].setAttribute("stroke-width", parseFloat(cs.strokeWidth) + "");
        if (cs.fillOpacity !== "1") dst[i].setAttribute("fill-opacity", cs.fillOpacity);
        if (cs.strokeOpacity !== "1") dst[i].setAttribute("stroke-opacity", cs.strokeOpacity);
      }
      if (cs.opacity !== "1") dst[i].setAttribute("opacity", cs.opacity);
      if (tag === "text" || tag === "tspan" || tag === "textPath") {
        dst[i].setAttribute("font-family", cs.fontFamily);
        dst[i].setAttribute("font-size", parseFloat(cs.fontSize) + "");
        dst[i].setAttribute("font-weight", cs.fontWeight);
        if (cs.letterSpacing !== "normal") dst[i].setAttribute("letter-spacing", parseFloat(cs.letterSpacing) + "");
      }
    }
    for (const use of Array.from(clone.querySelectorAll("use"))) {
      const ref = use.getAttribute("href") || use.getAttribute("xlink:href") || "";
      if (!ref.startsWith("#")) continue;
      const target = svg.ownerDocument.getElementById(ref.slice(1));
      if (!target) continue;
      const g = svg.ownerDocument.createElementNS("http://www.w3.org/2000/svg", "g");
      const x = parseFloat(use.getAttribute("x") || "0"), y = parseFloat(use.getAttribute("y") || "0");
      if (x || y) g.setAttribute("transform", `translate(${x} ${y})`);
      for (const a of ["fill", "stroke", "stroke-width", "opacity"]) if (use.hasAttribute(a)) g.setAttribute(a, use.getAttribute(a));
      if (target.tagName === "symbol") {
        for (const c of target.childNodes) g.appendChild(c.cloneNode(true));
      } else g.appendChild(target.cloneNode(true));
      use.replaceWith(g);
    }
    const r = svg.getBoundingClientRect();
    clone.setAttribute("width", r1(r.width) + "");
    clone.setAttribute("height", r1(r.height) + "");
    if (!clone.getAttribute("xmlns")) clone.setAttribute("xmlns", "http://www.w3.org/2000/svg");
    for (const a of Array.from(clone.attributes)) if (a.name === "class" || a.name === "style" || a.name.startsWith("data-")) clone.removeAttribute(a.name);
    // currentColor left on the root or a group: the color the icon inherits on the page.
    return new XMLSerializer().serializeToString(clone).replace(/currentColor/g, win.getComputedStyle(svg).color);
  };

  const collectTextPaths = (svg, win) => {
    const tps = Array.from(svg.querySelectorAll("textPath"));
    const out = [];
    for (const tp of tps) {
      const raw = tp.textContent || "";
      if (!raw.trim() || typeof tp.getNumberOfChars !== "function") continue;
      const textEl = tp.closest("text");
      const cs = win.getComputedStyle(tp);
      const tcs = textEl ? win.getComputedStyle(textEl) : cs;
      const fill = cs.fill && cs.fill !== "none" ? cs.fill : tcs.fill;
      const chars = [];
      const n = tp.getNumberOfChars();
      for (let i = 0; i < n && i < raw.length; i++) {
        const ch = raw[i];
        if (!ch || !ch.trim()) continue;
        try {
          const pt = tp.getStartPositionOfChar(i);
          const rot = tp.getRotationOfChar(i);
          chars.push({ c: ch, x: r1(pt.x), y: r1(pt.y), rot: r1(rot) });
        } catch (e) {}
      }
      if (chars.length) {
        out.push({
          text: raw.trim(),
          fontFamily: cs.fontFamily,
          fontSize: parseFloat(cs.fontSize) || 16,
          fontWeight: cs.fontWeight,
          fill: fill || "#000000",
          chars,
        });
      }
    }
    return out;
  };

  const pseudo = (el, which, win) => {
    const cs = win.getComputedStyle(el, "::" + which);
    if (!cs || cs.content === "none" || cs.content === "normal" || cs.display === "none") return null;
    let text = "";
    const m = /^"((?:[^"\\]|\\.)*)"$/.exec(cs.content);
    if (m) text = m[1].replace(/\\(.)/g, "$1");
    if (!text && !hasVisualBox(cs)) return null;
    if (!el.hasAttribute("data-h2t-p")) el.setAttribute("data-h2t-p", String(++pseudoMark));
    const box = { t: "pseudo", which, host: +el.getAttribute("data-h2t-p"), s: pick(cs, PROPS) };
    if (text) {
      box.text = text;
      box.runs = [{ start: 0, end: text.length, s: pick(cs, RUN_PROPS) }];
    }
    return box;
  };

  // The text a form field shows — its value, the selected option or the placeholder — as a text
  // box over the field's content area.
  const fieldText = (el, cs, win) => {
    const type = (el.getAttribute("type") || "text").toLowerCase();
    if (el.tagName === "INPUT" && ["checkbox", "radio", "range", "color", "file", "hidden", "image"].indexOf(type) >= 0) return null;
    let text = "", s = pick(cs, RUN_PROPS);
    if (el.tagName === "SELECT") text = el.selectedOptions && el.selectedOptions[0] ? el.selectedOptions[0].text : "";
    else if (el.value) text = type === "password" ? "•".repeat(el.value.length) : el.value;
    else if (el.placeholder) {
      text = el.placeholder;
      s = pick(win.getComputedStyle(el, "::placeholder"), RUN_PROPS);
    }
    if (!text) return null;
    if (!el.hasAttribute("data-h2t")) el.setAttribute("data-h2t", String(++mark));
    const r = rectOf(el, win);
    const px = (p) => parseFloat(cs[p]) || 0;
    const left = px("borderLeftWidth") + px("paddingLeft"), right = px("borderRightWidth") + px("paddingRight");
    const lh = parseFloat(cs.lineHeight) || parseFloat(cs.fontSize) * 1.2;
    const y = el.tagName === "TEXTAREA" ? r.y + px("borderTopWidth") + px("paddingTop") : r.y + (r.h - lh) / 2;
    return {
      t: "text", x: r.x + left, y: r1(y), w: r1(r.w - left - right), h: r1(lh), lines: 1, text,
      runs: [{ start: 0, end: text.length, n: +el.getAttribute("data-h2t"), s }],
      s: pick(cs, ["textAlign", "lineHeight", "whiteSpace"]), field: true,
    };
  };

  const walkEl = (el, win, docIndex) => {
    const cs = win.getComputedStyle(el);
    if (cs.display === "none" || cs.visibility === "hidden" || cs.visibility === "collapse") return null;
    if (parseFloat(cs.opacity) === 0) return null;
    const tag = el.tagName.toLowerCase();
    const base = { tag, ...rectOf(el, win) };
    if (el.id) base.id = el.id;
    const cls = typeof el.className === "string" ? el.className.trim() : "";
    if (cls) base.cls = cls;
    const role = el.getAttribute("role");
    if (role) base.role = role;
    const lab = label(el);
    if (lab) base.label = lab;
    // The untransformed size, for rotated boxes (the rectangle above is the rotated bounds).
    if (cs.transform !== "none") {
      const ow = el.offsetWidth !== undefined ? el.offsetWidth : parseFloat(cs.width);
      const oh = el.offsetHeight !== undefined ? el.offsetHeight : parseFloat(cs.height);
      if (ow > 0 && oh > 0) {
        base.ow = ow;
        base.oh = oh;
      }
    }

    if (el.namespaceURI === "http://www.w3.org/2000/svg") {
      if (tag !== "svg" || base.w === 0 || base.h === 0) return null;
      const out = { t: "svg", ...base, svg: svgMarkup(el, win), s: pick(cs, ["opacity", "transform", "position", "alignSelf", "flexGrow", "marginTop", "marginRight", "marginBottom", "marginLeft"]) };
      const tps = collectTextPaths(el, win);
      if (tps.length) out.textPaths = tps;
      return out;
    }
    if (tag === "img") {
      if (base.w === 0 || base.h === 0 || !el.currentSrc) return null;
      return { t: "img", ...base, di: docIndex, src: el.currentSrc, nw: el.naturalWidth, nh: el.naturalHeight, s: pick(cs, PROPS) };
    }
    if (tag === "canvas") {
      let src = "";
      try {
        src = el.toDataURL("image/png");
      } catch (e) {}
      if (!src || base.w === 0) return null;
      return { t: "img", ...base, di: docIndex, src, nw: el.width, nh: el.height, s: pick(cs, PROPS) };
    }
    if (tag === "iframe") {
      let inner = null;
      try {
        if (el.contentDocument && el.contentDocument.body) inner = walkDoc(el.contentDocument);
      } catch (e) {}
      if (!inner) return null;
      return { t: "iframe", ...base, title: el.getAttribute("title") || el.contentDocument.title || "", doc: inner, s: pick(cs, PROPS) };
    }

    if (tag === "input" || tag === "textarea" || tag === "select") {
      const box = { t: "el", ...base, s: pick(cs, PROPS) };
      const field = fieldText(el, cs, win);
      if (field) box.kids = [field];
      return box;
    }

    const kids = [];
    const before = pseudo(el, "before", win);
    if (before) kids.push(before);
    let run = [];
    const flush = () => {
      if (!run.length) return;
      const tb = textBox(run, win, el);
      if (tb) kids.push(tb);
      run = [];
    };
    for (const c of el.childNodes) {
      if (isInline(c, win)) {
        run.push(c);
        continue;
      }
      flush();
      if (c.nodeType === 1) {
        const k = walkEl(c, win, docIndex);
        if (k) kids.push(k);
      }
    }
    flush();
    const after = pseudo(el, "after", win);
    if (after) kids.push(after);
    if ((base.w === 0 || base.h === 0) && !kids.length) return null;
    const box = { t: "el", ...base, s: pick(cs, PROPS) };
    if (kids.length) box.kids = kids;
    return box;
  };

  // @font-face rules of a document's stylesheets (the inaccessible ones are skipped).
  const fontFaces = (doc) => {
    const out = [];
    const visitRules = (rules, baseURL) => {
      for (const rule of rules) {
        if (rule.type === CSSRule.FONT_FACE_RULE) {
          const st = rule.style;
          out.push({
            family: st.getPropertyValue("font-family").replace(/^["']|["']$/g, ""),
            weight: st.getPropertyValue("font-weight") || "400",
            style: st.getPropertyValue("font-style") || "normal",
            src: st.getPropertyValue("src"),
            range: st.getPropertyValue("unicode-range") || "",
            base: baseURL,
          });
        } else if (rule.cssRules) {
          visitRules(rule.cssRules, baseURL);
        }
        if (rule.type === CSSRule.IMPORT_RULE && rule.styleSheet) {
          try {
            visitRules(rule.styleSheet.cssRules, rule.styleSheet.href || baseURL);
          } catch (e) {}
        }
      }
    };
    for (const sheet of doc.styleSheets) {
      try {
        visitRules(sheet.cssRules, sheet.href || doc.baseURI);
      } catch (e) {}
    }
    return out;
  };

  // Families the document has loaded, from the FontFaceSet: it is readable even when the
  // stylesheet that brought the fonts is cross-origin (fonts.googleapis.com) and its
  // @font-face rules are not.
  const loadedFamilies = (doc) => {
    const out = [];
    try {
      doc.fonts.forEach((ff) => {
        const fam = (ff.family || "").replace(/^["']|["']$/g, "");
        if (fam && out.indexOf(fam) < 0) out.push(fam);
      });
    } catch (e) {}
    return out;
  };

  const walkDoc = (doc) => {
    const win = doc.defaultView;
    const index = docs.length;
    docs.push(doc);
    const body = doc.body;
    const root = walkEl(body, win, index) || { t: "el", tag: "body", x: 0, y: 0, w: 0, h: 0, s: {} };
    const de = doc.documentElement;
    root.x = 0;
    root.y = 0;
    root.w = Math.max(de.scrollWidth, body.scrollWidth, win.innerWidth);
    root.h = Math.max(de.scrollHeight, body.scrollHeight, win.innerHeight);
    // The page background: body's, else html's, else the canvas white.
    const bodyBg = win.getComputedStyle(body).backgroundColor;
    const htmlBg = win.getComputedStyle(de).backgroundColor;
    const clear = "rgba(0, 0, 0, 0)";
    root.pageBg = bodyBg !== clear ? bodyBg : htmlBg !== clear ? htmlBg : "rgb(255, 255, 255)";
    return { index, title: doc.title || "", root, fonts: fontFaces(doc), families: loadedFamilies(doc) };
  };

  const toBase64 = (buf) => {
    const bytes = new Uint8Array(buf);
    let s = "";
    for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000));
    return btoa(s);
  };

  window.__h2t = {
    walk() {
      docs = [];
      mark = 0;
      pseudoMark = 0;
      window.scrollTo(0, 0);
      return JSON.stringify(walkDoc(document));
    },
    // Bytes of a resource as the document that uses it sees it (blob: URLs live in their document).
    async fetch(docIndex, url) {
      const win = (docs[docIndex] || document).defaultView;
      const resp = await win.fetch(url);
      if (!resp.ok) throw new Error("HTTP " + resp.status);
      return { type: resp.headers.get("content-type") || "", data: toBase64(await resp.arrayBuffer()) };
    },
    // Any image the browser decodes → PNG bytes (base64), for formats Figma does not import.
    async toPNG(dataURL) {
      const img = new Image();
      img.src = dataURL;
      await img.decode();
      const c = document.createElement("canvas");
      c.width = img.naturalWidth || 1;
      c.height = img.naturalHeight || 1;
      c.getContext("2d").drawImage(img, 0, 0);
      return c.toDataURL("image/png").replace(/^data:image\/png;base64,/, "");
    },
  };
})();
