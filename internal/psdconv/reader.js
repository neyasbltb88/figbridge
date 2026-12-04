var psdReader = (function(exports) {
  "use strict";var __defProp = Object.defineProperty;
var __typeError = (msg) => {
  throw TypeError(msg);
};
var __defNormalProp = (obj, key, value) => key in obj ? __defProp(obj, key, { enumerable: true, configurable: true, writable: true, value }) : obj[key] = value;
var __publicField = (obj, key, value) => __defNormalProp(obj, typeof key !== "symbol" ? key + "" : key, value);
var __accessCheck = (obj, member, msg) => member.has(obj) || __typeError("Cannot " + msg);
var __privateGet = (obj, member, getter) => (__accessCheck(obj, member, "read from private field"), getter ? getter.call(obj) : member.get(obj));
var __privateAdd = (obj, member, value) => member.has(obj) ? __typeError("Cannot add the same private member more than once") : member instanceof WeakSet ? member.add(obj) : member.set(obj, value);
var __privateSet = (obj, member, value, setter) => (__accessCheck(obj, member, "write to private field"), setter ? setter.call(obj, value) : member.set(obj, value), value);
var __privateMethod = (obj, member, method) => (__accessCheck(obj, member, "access private method"), method);

  var _reader, _header, _resources, _layer, _reader2, _resources2, _engineData, _TypeTool_instances, scale_get, _reader3, _resources3, _image, _parent, _LayerBackedNode_instances, locked_fn, offsetInComp_fn, compSettings_fn, _box, _reader4, _colorTable, _planes, _reader5, _cache, _Resources_instances, parse_fn, _reader6, _resourcesOffset, _layersOffset, _imageOffset, _resources4, _layerSection, _image2, _tree, _patterns, _linkedFiles, _PSD_instances, layers_get;
  async function transform(input, stream) {
    const writer = stream.writable.getWriter();
    const reader = stream.readable.getReader();
    const output = [];
    const write = async () => {
      for (const bytes of input)
        await writer.write(bytes);
      await writer.close();
    };
    const read = async () => {
      for (let r = await reader.read(); !r.done; r = await reader.read())
        output.push(r.value);
    };
    await Promise.all([write(), read()]);
    return output;
  }
  function concat(parts) {
    const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
    let offset = 0;
    for (const p of parts) {
      out.set(p, offset);
      offset += p.length;
    }
    return out;
  }
  const inflate = async (bytes) => concat(await transform([bytes], new DecompressionStream("deflate")));
  const CRC_TABLE = Array.from({ length: 256 }, (_, n) => {
    for (let k = 0; k < 8; k++)
      n = n & 1 ? 3988292384 ^ n >>> 1 : n >>> 1;
    return n >>> 0;
  });
  function crc32(parts) {
    let crc = 4294967295;
    for (const bytes of parts)
      for (const b of bytes)
        crc = CRC_TABLE[(crc ^ b) & 255] ^ crc >>> 8;
    return (crc ^ 4294967295) >>> 0;
  }
  function chunk(type, data) {
    const head = new Uint8Array(8);
    new DataView(head.buffer).setUint32(0, data.reduce((n, d) => n + d.length, 0));
    for (let i = 0; i < 4; i++)
      head[4 + i] = type.charCodeAt(i);
    const crc = new Uint8Array(4);
    new DataView(crc.buffer).setUint32(0, crc32([head.subarray(4), ...data]));
    return [head, ...data, crc];
  }
  const iccColorSpace = (profile) => String.fromCharCode(...profile.subarray(16, 20));
  const ICCP_NAME = new TextEncoder().encode("ICC profile\0\0");
  async function encodePng({ width, height, data }, { iccProfile } = {}) {
    if (width === 0 || height === 0)
      throw new Error("Cannot encode an empty image as PNG");
    const channels = data.length / (width * height);
    if (channels !== 1 && channels !== 4)
      throw new Error(`Expected 1 or 4 bytes per pixel, got ${channels}`);
    const space = iccProfile && iccColorSpace(iccProfile);
    if (space !== void 0 && space !== (channels === 4 ? "RGB " : "GRAY")) {
      throw new Error(`Cannot embed a '${space}' ICC profile in a ${channels === 4 ? "RGBA" : "grayscale"} PNG`);
    }
    const header = new Uint8Array(13);
    const view = new DataView(header.buffer);
    view.setUint32(0, width);
    view.setUint32(4, height);
    header[8] = 8;
    header[9] = channels === 4 ? 6 : 0;
    const rowLength = width * channels;
    const blockRows = Math.max(1, Math.floor(2 ** 20 / (rowLength + 1)));
    function* rows() {
      for (let start = 0; start < height; start += blockRows) {
        const count = Math.min(blockRows, height - start);
        const block = new Uint8Array((rowLength + 1) * count);
        for (let y = 0; y < count; y++) {
          const row = (start + y) * rowLength;
          block.set(data.subarray(row, row + rowLength), y * (rowLength + 1) + 1);
        }
        yield block;
      }
    }
    return concat([
      new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10]),
      ...chunk("IHDR", [header]),
      ...iccProfile ? chunk("iCCP", [ICCP_NAME, ...await transform([iccProfile], new CompressionStream("deflate"))]) : [],
      ...chunk("IDAT", await transform(rows(), new CompressionStream("deflate"))),
      ...chunk("IEND", [])
    ]);
  }
  function colorModel(header, resources) {
    const { mode, depth, channels, modeName } = header;
    if (mode === 0 !== (depth === 1))
      throw new Error(`Decoding ${depth}-bit ${modeName} images is not supported`);
    switch (mode) {
      case 0:
      // Bitmap, expanded to grayscale
      case 1:
      // Grayscale
      case 8:
        return {
          colorCount: 1,
          writer: (plane) => {
            const g = plane(0);
            return (i, out, o) => {
              out[o] = out[o + 1] = out[o + 2] = g[i];
            };
          }
        };
      case 2: {
        if (depth !== 8)
          throw new Error(`Unexpected ${depth}-bit indexed image`);
        const colors = header.colorModeData;
        if (colors.length < 768)
          throw new Error(`Indexed image color table is ${colors.length} bytes, expected 768`);
        const { indexedColorCount: count = 256, transparencyIndex: transparentIndex } = resources();
        return {
          colorCount: 1,
          writer: (plane) => {
            const p = plane(0);
            return (i, out, o) => {
              const index = p[i];
              out[o] = colors[index];
              out[o + 1] = colors[256 + index];
              out[o + 2] = colors[512 + index];
              if (index >= count || index === transparentIndex)
                out[o + 3] = 0;
            };
          }
        };
      }
      case 3:
        return {
          colorCount: 3,
          writer: (plane) => {
            const [r, g, b] = [plane(0), plane(1), plane(2)];
            return (i, out, o) => {
              out[o] = r[i];
              out[o + 1] = g[i];
              out[o + 2] = b[i];
            };
          }
        };
      case 7:
        if (channels !== 3 && channels !== 4)
          throw new Error(`Decoding ${channels}-channel multichannel images is not supported`);
      // falls through
      case 4:
        return {
          colorCount: mode === 7 ? channels : 4,
          writer: (plane) => {
            const [c, m, y, k] = [plane(0), plane(1), plane(2), plane(3, 255)];
            return (i, out, o) => {
              const black = 255 - k[i];
              out[o] = inkToRgb(255 - c[i], black);
              out[o + 1] = inkToRgb(255 - m[i], black);
              out[o + 2] = inkToRgb(255 - y[i], black);
            };
          }
        };
      case 9:
        return {
          colorCount: 3,
          writer: (plane) => {
            const [l, a, b] = [plane(0), plane(1), plane(2)];
            return (i, out, o) => out.set(labToRgb(l[i], a[i], b[i]), o);
          }
        };
      default:
        throw new Error(`Decoding ${modeName} images is not supported`);
    }
  }
  function toRgba(model, planes, pixels2) {
    const write = model.writer((id, fill = 0) => planes.get(id) ?? new Uint8Array(pixels2).fill(fill));
    const alpha = planes.get(-1);
    const out = new Uint8ClampedArray(pixels2 * 4);
    for (let i = 0, o = 0; i < pixels2; i++, o += 4) {
      out[o + 3] = alpha ? alpha[i] : 255;
      write(i, out, o);
    }
    return out;
  }
  const rowBytes = (width, depth) => Math.ceil(width * depth / 8);
  function unpackBits(r, counts, rowLength) {
    const out = new Uint8Array(rowLength * counts.length);
    let o = 0;
    for (const count of counts) {
      const end = r.pos + count;
      while (r.pos < end) {
        const n = r.int8();
        if (n >= 0) {
          out.set(r.bytesView(n + 1), o);
          o += n + 1;
        } else if (n !== -128) {
          out.fill(r.uint8(), o, o + 1 - n);
          o += 1 - n;
        }
      }
    }
    return out;
  }
  function unpredict(data, width, height, depth) {
    if (depth === 8) {
      for (let y = 0; y < height; y++) {
        for (let i = y * width + 1; i < (y + 1) * width; i++)
          data[i] = data[i] + data[i - 1] & 255;
      }
    } else if (depth === 16) {
      const view = new DataView(data.buffer, data.byteOffset, data.byteLength);
      for (let y = 0; y < height; y++) {
        for (let x = 1; x < width; x++) {
          const i = (y * width + x) * 2;
          view.setUint16(i, view.getUint16(i) + view.getUint16(i - 2));
        }
      }
    } else {
      throw new Error(`ZIP prediction is not supported for ${depth}-bit images`);
    }
    return data;
  }
  function to8Bit(data, depth, width, height) {
    if (depth === 8)
      return data;
    if (depth === 16) {
      const out2 = new Uint8Array(data.length / 2);
      for (let i = 0; i < out2.length; i++)
        out2[i] = data[i * 2];
      return out2;
    }
    const out = new Uint8Array(width * height);
    const stride = rowBytes(width, 1);
    for (let y = 0; y < height; y++) {
      for (let x = 0; x < width; x++) {
        out[y * width + x] = data[y * stride + (x >> 3)] & 128 >> (x & 7) ? 0 : 255;
      }
    }
    return out;
  }
  async function readPlanes(r, compression, end, count, width, height, header) {
    const { depth } = header;
    if (depth !== 1 && depth !== 8 && depth !== 16)
      throw new Error(`Decoding ${depth}-bit images is not supported`);
    if (width === 0 || height === 0)
      return Array.from({ length: count }, () => new Uint8Array());
    const stride = rowBytes(width, depth);
    const planeBytes = stride * height;
    let planes;
    switch (compression) {
      case 0:
        planes = Array.from({ length: count }, () => r.bytesView(planeBytes));
        break;
      case 1: {
        const counts = Array.from({ length: count * height }, () => header.isBig ? r.uint32() : r.uint16());
        planes = Array.from({ length: count }, (_, c) => unpackBits(r, counts.slice(c * height, (c + 1) * height), stride));
        break;
      }
      case 2:
      case 3: {
        const data = await inflate(r.bytesView(end - r.pos));
        planes = Array.from({ length: count }, (_, c) => data.subarray(c * planeBytes, (c + 1) * planeBytes));
        if (compression === 3)
          for (const plane of planes)
            unpredict(plane, width, height, depth);
        break;
      }
      default:
        throw new Error(`Unknown compression type ${compression}`);
    }
    return planes.map((plane) => to8Bit(plane, depth, width, height));
  }
  async function readLayerChannel(reader, channel, width, height, header) {
    const r = reader.at(channel.offset);
    return (await readPlanes(r, r.uint16(), channel.offset + channel.length, 1, width, height, header))[0];
  }
  async function decodePlanes(reader, header, planes) {
    const { width, height } = header;
    const model = colorModel(header, () => ({ indexedColorCount: void 0, transparencyIndex: void 0 }));
    const decoded = /* @__PURE__ */ new Map();
    for (const p of planes)
      decoded.set(p.id, (await readPlanes(reader.at(p.offset), p.compression, p.end, 1, width, height, header))[0]);
    return { width, height, data: toRgba(model, decoded, width * height) };
  }
  const inkToRgb = (ink, k) => Math.min(Math.max(65535 - (ink * (255 - k) + (k << 8)) >> 8, 0), 255);
  function labToRgb(l, a, b) {
    const fy = (l * 100 / 255 + 16) / 116;
    const fx = fy + (a - 128) / 500;
    const fz = fy - (b - 128) / 200;
    const inverse = (t) => t > 6 / 29 ? t ** 3 : 3 * (6 / 29) ** 2 * (t - 4 / 29);
    const [x, y, z] = [0.95047 * inverse(fx), inverse(fy), 1.08883 * inverse(fz)];
    const gamma = (v) => {
      const c = v > 31308e-7 ? 1.055 * v ** (1 / 2.4) - 0.055 : 12.92 * v;
      return Math.round(Math.min(Math.max(c, 0), 1) * 255);
    };
    return [
      gamma(3.2406 * x - 1.5372 * y - 0.4986 * z),
      gamma(-0.9689 * x + 1.8758 * y + 0.0415 * z),
      gamma(0.0557 * x - 0.204 * y + 1.057 * z)
    ];
  }
  function rgbProfile(resources, { embedProfile = true }) {
    const profile = embedProfile ? resources.iccProfile : void 0;
    return profile && iccColorSpace(profile) === "RGB " ? profile : void 0;
  }
  class CompositeImage {
    constructor(reader, header, resources) {
      __privateAdd(this, _reader);
      __privateAdd(this, _header);
      __privateAdd(this, _resources);
      __privateSet(this, _reader, reader);
      __privateSet(this, _header, header);
      __privateSet(this, _resources, resources);
    }
    get width() {
      return __privateGet(this, _header).width;
    }
    get height() {
      return __privateGet(this, _header).height;
    }
    /**
     * Decodes the pixels. Photoshop only stores a full composite when "Maximize Compatibility"
     * is enabled; otherwise this is blank. Each call decodes again and returns new pixels, which
     * aren't kept, so hold on to the result if you need it more than once.
     */
    async decode() {
      const header = __privateGet(this, _header);
      const { width, height, channels: count } = header;
      const model = colorModel(header, __privateGet(this, _resources));
      const r = __privateGet(this, _reader).at(__privateGet(this, _reader).pos);
      const planes = await readPlanes(r, r.uint16(), r.bytes.length, count, width, height, header);
      const channels = new Map(planes.slice(0, model.colorCount).entries());
      if (count === model.colorCount + 1)
        channels.set(-1, planes[model.colorCount]);
      return { width, height, data: toRgba(model, channels, width * height) };
    }
    /** Encodes `decode()` as a PNG, with the document's ICC profile when it's an RGB profile (see `options`). */
    async toPng(options = {}) {
      return encodePng(await this.decode(), { iccProfile: rgbProfile(__privateGet(this, _resources).call(this), options) });
    }
  }
  _reader = new WeakMap();
  _header = new WeakMap();
  _resources = new WeakMap();
  class LayerImage {
    constructor(layer, reader, resources) {
      __privateAdd(this, _layer);
      __privateAdd(this, _reader2);
      __privateAdd(this, _resources2);
      __privateSet(this, _layer, layer);
      __privateSet(this, _reader2, reader);
      __privateSet(this, _resources2, resources);
    }
    get width() {
      return __privateGet(this, _layer).width;
    }
    get height() {
      return __privateGet(this, _layer).height;
    }
    /** Whether the layer has a user (pixel) mask. */
    get hasMask() {
      return __privateGet(this, _layer).mask !== void 0 && __privateGet(this, _layer).channels.some((c) => c.id === -2);
    }
    /**
     * Decodes the layer pixels. The mask is not applied; see `decodeMask()`. Like the composite,
     * each call decodes again and the pixels aren't kept.
     */
    async decode() {
      const { header, width, height } = __privateGet(this, _layer);
      const model = colorModel(header, __privateGet(this, _resources2));
      const planes = /* @__PURE__ */ new Map();
      for (const channel of __privateGet(this, _layer).channels) {
        if (channel.id < -1)
          continue;
        planes.set(channel.id, await readLayerChannel(__privateGet(this, _reader2), channel, width, height, header));
      }
      return { width, height, data: toRgba(model, planes, width * height) };
    }
    /** Decodes the user mask as grayscale, positioned at `layer.mask`. */
    async decodeMask() {
      const { mask, channels, header } = __privateGet(this, _layer);
      const channel = channels.find((c) => c.id === -2);
      if (!mask || !channel)
        return void 0;
      return { width: mask.width, height: mask.height, data: await readLayerChannel(__privateGet(this, _reader2), channel, mask.width, mask.height, header) };
    }
    /** Encodes `decode()` as a PNG, with the document's ICC profile when it's an RGB profile (see `options`). */
    async toPng(options = {}) {
      return encodePng(await this.decode(), { iccProfile: rgbProfile(__privateGet(this, _resources2).call(this), options) });
    }
  }
  _layer = new WeakMap();
  _reader2 = new WeakMap();
  _resources2 = new WeakMap();
  const UNITS$1 = {
    "#Ang": "Angle",
    "#Rsl": "Density",
    "#Rlt": "Distance",
    "#Nne": "None",
    "#Prc": "Percent",
    "#Pxl": "Pixels",
    "#Mlm": "Millimeters",
    "#Pnt": "Points"
  };
  function readDescriptor(r) {
    const data = { class: readClass(r) };
    const count = r.int32();
    for (let i = 0; i < count; i++) {
      const key = readId(r);
      data[key] = readItem(r, r.ascii(4));
    }
    return data;
  }
  function readClass(r) {
    return { name: r.unicode(), id: readId(r) };
  }
  function readId(r) {
    const len = r.int32();
    return r.ascii(len === 0 ? 4 : len);
  }
  function readItem(r, type) {
    switch (type) {
      case "bool":
        return r.bool();
      case "type":
      case "GlbC":
        return readClass(r);
      case "Objc":
      case "GlbO":
        return readDescriptor(r);
      case "doub":
        return r.float64();
      case "enum":
        return { type: readId(r), value: readId(r) };
      case "alis":
        return r.ascii(r.int32());
      case "Pth ": {
        r.skip(4);
        const sig = r.ascii(4);
        r.skip(4);
        const chars = r.view.getInt32(r.pos, true);
        r.skip(4);
        return { sig, path: r.unicode(chars) };
      }
      case "long":
        return r.int32();
      case "comp":
        return r.int64();
      case "VlLs": {
        const count = r.int32();
        return Array.from({ length: count }, () => readItem(r, r.ascii(4)));
      }
      case "tdta":
        return r.bytesView(r.int32());
      case "obj ":
        return readReference(r);
      case "TEXT":
        return r.unicode();
      case "UntF":
        return readUnit(r, () => r.float64());
      case "UnFl": {
        const id = r.ascii(4);
        const count = r.int32();
        return { id, unit: UNITS$1[id], values: Array.from({ length: count }, () => r.float64()) };
      }
      case "ObAr":
        r.skip(4);
        return readDescriptor(r);
      default:
        throw new Error(`Unsupported descriptor item type '${type}' at offset ${r.pos - 4}`);
    }
  }
  function readUnit(r, read) {
    const id = r.ascii(4);
    return { id, unit: UNITS$1[id], value: read() };
  }
  function readReference(r) {
    const count = r.int32();
    const items = [];
    for (let i = 0; i < count; i++) {
      const type = r.ascii(4);
      let value;
      switch (type) {
        case "prop":
          value = { class: readClass(r), id: readId(r) };
          break;
        case "Clss":
          value = readClass(r);
          break;
        case "Enmr":
          value = { class: readClass(r), type: readId(r), value: readId(r) };
          break;
        case "Idnt":
        case "indx":
        case "rele":
          value = r.int32();
          break;
        case "name":
          value = r.unicode();
          break;
        default:
          throw new Error(`Unsupported descriptor reference type '${type}' at offset ${r.pos - 4}`);
      }
      items.push({ type, value });
    }
    return items;
  }
  const BLEND_MODES$1 = {
    Nrml: "normal",
    Dslv: "dissolve",
    Drkn: "darken",
    Mltp: "multiply",
    CBrn: "color_burn",
    linearBurn: "linear_burn",
    darkerColor: "darker_color",
    Lghn: "lighten",
    Scrn: "screen",
    CDdg: "color_dodge",
    linearDodge: "linear_dodge",
    lighterColor: "lighter_color",
    Ovrl: "overlay",
    SftL: "soft_light",
    HrdL: "hard_light",
    vividLight: "vivid_light",
    linearLight: "linear_light",
    pinLight: "pin_light",
    hardMix: "hard_mix",
    Dfrn: "difference",
    Xclu: "exclusion",
    blendSubtraction: "subtract",
    blendDivide: "divide",
    H: "hue",
    Strt: "saturation",
    Clr: "color",
    Lmns: "luminosity",
    passThrough: "passthru"
  };
  const num = (v) => typeof v === "object" && v !== null ? v.value : v ?? 0;
  const percent = (v) => num(v) / 100;
  const enumValue = (v) => v?.value?.trim();
  const blendMode = (v) => {
    const value = enumValue(v);
    return value === void 0 ? void 0 : BLEND_MODES$1[value] ?? value;
  };
  const contour = (v) => v?.["Nm  "];
  const pattern = (v) => v ? { name: v["Nm  "], id: v.Idnt } : void 0;
  function descriptorColor(c) {
    if (!c)
      return void 0;
    const round = (values) => values.map((v) => Math.round(Math.min(Math.max(v, 0), 255)));
    switch (c.class.id) {
      case "RGBC":
        return "redFloat" in c ? round([c.redFloat * 255, c.greenFloat * 255, c.blueFloat * 255]) : round([c["Rd  "], c["Grn "], c["Bl  "]]);
      case "Grsc": {
        const gray = 255 - num(c["Gry "]) * 255 / 100;
        return round([gray, gray, gray]);
      }
      case "HSBC": {
        const [h, s, v] = [num(c["H   "]) / 60, c["Strt"] / 100, c["Brgh"] / 100];
        const f = (n) => {
          const k = (n + h) % 6;
          return 255 * (v - v * s * Math.max(0, Math.min(k, 4 - k, 1)));
        };
        return round([f(5), f(3), f(1)]);
      }
      case "CMYC": {
        const k = c["Blck"] / 100;
        return round([c["Cyn "], c["Mgnt"], c["Ylw "]].map((v) => 255 * (1 - v / 100) * (1 - k)));
      }
      case "LbCl":
        return labToRgb(c["Lmnc"] * 255 / 100, c["A   "] + 128, c["B   "] + 128);
      default:
        return void 0;
    }
  }
  function gradient(g) {
    if (!g)
      return void 0;
    const stop = (s) => ({ location: s.Lctn / 4096, midpoint: s.Mdpn / 100 });
    return {
      name: g["Nm  "],
      type: enumValue(g.GrdF),
      smoothness: (g.Intr ?? 4096) / 4096,
      colorStops: (g.Clrs ?? []).map((s) => ({ ...stop(s), color: descriptorColor(s["Clr "]) })),
      opacityStops: (g.Trns ?? []).map((s) => ({ ...stop(s), opacity: percent(s.Opct) }))
    };
  }
  const effect = (d) => ({ enabled: d.enab ?? false, blendMode: blendMode(d["Md  "]), opacity: percent(d.Opct) });
  const shadow = (d) => ({
    ...effect(d),
    color: descriptorColor(d["Clr "]),
    angle: num(d.lagl),
    useGlobalLight: d.uglg ?? false,
    distance: num(d.Dstn),
    spread: num(d.Ckmt),
    size: num(d.blur),
    noise: percent(d.Nose),
    antiAlias: d.AntA ?? false,
    contour: contour(d.TrnS)
  });
  const glow = (d) => ({
    ...effect(d),
    color: descriptorColor(d["Clr "]),
    gradient: gradient(d.Grad),
    technique: enumValue(d.GlwT),
    spread: num(d.Ckmt),
    size: num(d.blur),
    noise: percent(d.Nose),
    jitter: percent(d.ShdN),
    range: percent(d.Inpr),
    source: enumValue(d.glwS),
    antiAlias: d.AntA ?? false,
    contour: contour(d.TrnS)
  });
  const bevel = (d) => ({
    enabled: d.enab ?? false,
    style: enumValue(d.bvlS),
    technique: enumValue(d.bvlT),
    depth: percent(d.srgR),
    direction: enumValue(d.bvlD) === "Out" ? "down" : "up",
    size: num(d.blur),
    soften: num(d.Sftn),
    angle: num(d.lagl),
    altitude: num(d.Lald),
    useGlobalLight: d.uglg ?? false,
    highlight: { blendMode: blendMode(d.hglM), color: descriptorColor(d.hglC), opacity: percent(d.hglO) },
    shadow: { blendMode: blendMode(d.sdwM), color: descriptorColor(d.sdwC), opacity: percent(d.sdwO) },
    antiAlias: d.AntA ?? false,
    contour: contour(d.TrnS)
  });
  const satin = (d) => ({
    ...effect(d),
    color: descriptorColor(d["Clr "]),
    angle: num(d.lagl),
    distance: num(d.Dstn),
    size: num(d.blur),
    invert: d.Invr ?? false,
    antiAlias: d.AntA ?? false,
    contour: contour(d.MpgS)
  });
  const gradientOverlay = (d) => ({
    ...effect(d),
    gradient: gradient(d.Grad),
    angle: num(d.Angl),
    style: enumValue(d.Type),
    reverse: d.Rvrs ?? false,
    alignWithLayer: d.Algn ?? false,
    scale: percent(d["Scl "]),
    offset: { x: num(d.Ofst?.Hrzn), y: num(d.Ofst?.Vrtc) }
  });
  const stroke = (d) => ({
    ...effect(d),
    size: num(d["Sz  "]),
    position: enumValue(d.Styl),
    fillType: enumValue(d.PntT),
    color: descriptorColor(d["Clr "]),
    gradient: gradient(d.Grad),
    pattern: pattern(d.Ptrn)
  });
  function readLayerStyles(data) {
    const list = (single, multi) => multi && data[multi] || (data[single] ? [data[single]] : []);
    return {
      enabled: data.masterFXSwitch ?? true,
      scale: data["Scl "] ? percent(data["Scl "]) : 1,
      dropShadows: list("DrSh", "dropShadowMulti").map(shadow),
      innerShadows: list("IrSh", "innerShadowMulti").map(shadow),
      outerGlows: list("OrGl").map(glow),
      innerGlows: list("IrGl").map(glow),
      bevels: list("ebbl").map(bevel),
      satins: list("ChFX").map(satin),
      colorOverlays: list("SoFi", "solidFillMulti").map((d) => ({ ...effect(d), color: descriptorColor(d["Clr "]) })),
      gradientOverlays: list("GrFl", "gradientFillMulti").map(gradientOverlay),
      patternOverlays: list("patternFill").map((d) => ({
        ...effect(d),
        pattern: pattern(d.Ptrn),
        scale: percent(d["Scl "]),
        alignWithLayer: d.Algn ?? false
      })),
      strokes: list("FrFX", "frameFXMulti").map(stroke),
      data
    };
  }
  function readPathRecords(r, count) {
    return Array.from({ length: count }, () => readPathRecord(r));
  }
  function readPathRecord(r) {
    const start = r.pos;
    const recordType = r.int16();
    let record;
    const point = () => ({ vert: r.pathNumber(), horiz: r.pathNumber() });
    switch (recordType) {
      case 0:
      case 3:
        record = { recordType, numPoints: r.int16(), operation: r.int16() };
        break;
      case 1:
      case 2:
      case 4:
      case 5:
        record = {
          recordType,
          closed: recordType <= 2,
          linked: recordType === 1 || recordType === 4,
          preceding: point(),
          anchor: point(),
          leaving: point()
        };
        break;
      case 7: {
        const [top, left, bottom, right, resolution] = [0, 0, 0, 0, 0].map(() => r.pathNumber());
        record = { recordType, clipboard: { top, left, bottom, right, resolution } };
        break;
      }
      case 8:
        record = { recordType, initialFill: r.int16() };
        break;
      case 6:
        record = { recordType };
        break;
      default:
        throw new Error(`Unknown path record type ${recordType} at offset ${start}`);
    }
    r.seek(start + 26);
    return record;
  }
  function pathToSvg(records, width, height) {
    const num2 = (n) => String(Math.round(n * 1e3) / 1e3 + 0);
    const xy = (p) => `${num2(p.horiz * width)} ${num2(p.vert * height)}`;
    const subpaths = [];
    records.forEach((record, i) => {
      if (record.recordType === 0 || record.recordType === 3) {
        subpaths.push({ closed: record.recordType === 0, operation: record.operation, numPoints: record.numPoints, knots: [] });
      } else if ("anchor" in record) {
        const subpath = subpaths.at(-1);
        if (!subpath || subpath.knots.length === subpath.numPoints || subpath.closed !== record.closed) {
          throw new Error(`Path record ${i} is a knot outside of a ${record.closed ? "closed" : "open"} subpath`);
        }
        subpath.knots.push(record);
      }
    });
    const components = [];
    for (const { closed, operation, numPoints, knots } of subpaths) {
      if (knots.length !== numPoints)
        throw new Error(`Subpath has ${knots.length} of its ${numPoints} knots`);
      let d = "";
      if (knots.length) {
        const segments = knots.slice(1).map((k, i) => `C${xy(knots[i].leaving)} ${xy(k.preceding)} ${xy(k.anchor)}`);
        if (closed)
          segments.push(`C${xy(knots.at(-1).leaving)} ${xy(knots[0].preceding)} ${xy(knots[0].anchor)}Z`);
        d = `M${xy(knots[0].anchor)}${segments.join("")}`;
      }
      if (operation !== -1)
        components.push({ operation, d });
      else if (components.length)
        components.at(-1).d += d;
      else
        throw new Error("The first subpath continues a shape component that does not exist");
    }
    return components;
  }
  const SHAPE_TYPES = { 1: "rectangle", 2: "roundedRectangle", 4: "line", 5: "ellipse" };
  const ALIGNMENTS$1 = { strokeStyleAlignInside: "inside", strokeStyleAlignCenter: "center", strokeStyleAlignOutside: "outside" };
  const CAPS$1 = { strokeStyleButtCap: "butt", strokeStyleRoundCap: "round", strokeStyleSquareCap: "square" };
  const JOINS = { strokeStyleMiterJoin: "miter", strokeStyleRoundJoin: "round", strokeStyleBevelJoin: "bevel" };
  const lookup$1 = (table, v) => table[enumValue(v)];
  function pixels(v, resolution) {
    switch (v.id) {
      case "#Pxl":
        return v.value;
      case "#Pnt":
        return v.value * resolution / 72;
      case "#Mlm":
        return v.value * resolution / 25.4;
      default:
        throw new Error(`Unsupported shape unit '${v.id}'`);
    }
  }
  const shapeContent = (d) => ({
    color: descriptorColor(d?.["Clr "]),
    gradient: gradient(d?.Grad),
    pattern: pattern(d?.Ptrn)
  });
  function vectorShape(d) {
    const res = d.keyOriginResolution;
    const px = (v) => pixels(v, res);
    const box = d.keyOriginShapeBBox;
    const radii = d.keyOriginRRectRadii;
    const point = (p) => ({ x: p.Hrzn, y: p.Vrtc });
    return {
      type: SHAPE_TYPES[d.keyOriginType],
      invalidated: d.keyShapeInvalidated ?? false,
      index: d.keyOriginIndex,
      bounds: box && { top: px(box["Top "]), left: px(box.Left), bottom: px(box.Btom), right: px(box.Rght) },
      radii: radii && {
        topLeft: px(radii.topLeft),
        topRight: px(radii.topRight),
        bottomRight: px(radii.bottomRight),
        bottomLeft: px(radii.bottomLeft)
      },
      line: d.keyOriginLineStart && {
        start: point(d.keyOriginLineStart),
        end: point(d.keyOriginLineEnd),
        weight: d.keyOriginLineWeight
      },
      data: d
    };
  }
  const readVectorOrigination = (d) => ({
    shapes: (d.keyDescriptorList ?? []).map(vectorShape),
    data: d
  });
  const readVectorFill = (d) => ({ ...shapeContent(d), data: d });
  function readVectorStroke(d) {
    const res = d.strokeStyleResolution;
    return {
      ...shapeContent(d.strokeStyleContent),
      enabled: d.strokeEnabled,
      fillEnabled: d.fillEnabled,
      width: pixels(d.strokeStyleLineWidth, res),
      alignment: lookup$1(ALIGNMENTS$1, d.strokeStyleLineAlignment),
      cap: lookup$1(CAPS$1, d.strokeStyleLineCapType),
      join: lookup$1(JOINS, d.strokeStyleLineJoinType),
      miterLimit: d.strokeStyleMiterLimit,
      dashes: d.strokeStyleLineDashSet.map((v) => v.value),
      dashOffset: pixels(d.strokeStyleLineDashOffset, res),
      opacity: percent(d.strokeStyleOpacity),
      blendMode: blendMode(d.strokeStyleBlendMode),
      data: d
    };
  }
  const utf16$1 = new TextDecoder("utf-16be");
  const isSpace = (b) => b === 32 || b === 9 || b === 10 || b === 13 || b === 0;
  const isDelimiter = (b) => isSpace(b) || b === 47 || b === 91 || b === 93 || b === 60 || b === 62 || b === 40;
  function parseEngineData(bytes) {
    let pos = 0;
    const skipSpace = () => {
      while (pos < bytes.length && isSpace(bytes[pos]))
        pos++;
    };
    const word = () => {
      const start = pos;
      while (pos < bytes.length && !isDelimiter(bytes[pos]))
        pos++;
      return String.fromCharCode(...bytes.subarray(start, pos));
    };
    const string = () => {
      pos++;
      const out = [];
      for (; ; ) {
        if (pos >= bytes.length)
          throw new Error("Unterminated EngineData string");
        const b = bytes[pos++];
        if (b === 41)
          break;
        out.push(b === 92 ? bytes[pos++] : b);
      }
      if (out[0] === 254 && out[1] === 255)
        return utf16$1.decode(new Uint8Array(out.slice(2)));
      return String.fromCharCode(...out);
    };
    const value = () => {
      skipSpace();
      const b = bytes[pos];
      if (b === 60 && bytes[pos + 1] === 60) {
        pos += 2;
        const dict = {};
        for (; ; ) {
          skipSpace();
          if (bytes[pos] === 62 && bytes[pos + 1] === 62) {
            pos += 2;
            return dict;
          }
          if (bytes[pos] !== 47)
            throw new Error(`Expected EngineData key at offset ${pos}`);
          pos++;
          dict[word()] = value();
        }
      }
      if (b === 91) {
        pos++;
        const list = [];
        for (; ; ) {
          skipSpace();
          if (bytes[pos] === 93) {
            pos++;
            return list;
          }
          list.push(value());
        }
      }
      if (b === 40)
        return string();
      if (b === 47) {
        pos++;
        return word();
      }
      const token = word();
      if (token === "true")
        return true;
      if (token === "false")
        return false;
      const n = Number(token);
      if (token === "" || Number.isNaN(n))
        throw new Error(`Unexpected EngineData token '${token}' at offset ${pos}`);
      return n;
    };
    const root = value();
    if (typeof root !== "object" || Array.isArray(root))
      throw new Error("EngineData root is not a dictionary");
    return root;
  }
  const CAPS = ["normal", "small-caps", "all-caps"];
  const BASELINES = ["normal", "superscript", "subscript"];
  const lookup = (values, key, index) => {
    const value = values[index];
    if (value === void 0)
      throw new Error(`Unknown ${key} value: ${index}`);
    return value;
  };
  const ALIGNMENTS = ["left", "right", "center", "justify"];
  const readTransform = (r) => ({
    xx: r.float64(),
    xy: r.float64(),
    yx: r.float64(),
    yy: r.float64(),
    tx: r.float64(),
    ty: r.float64()
  });
  const toRGBA = (values) => {
    const [a, r, g, b] = values.map((v) => Math.round(v * 255));
    return [r, g, b, a];
  };
  const uniq = (values) => [...new Map(values.map((v) => [JSON.stringify(v), v])).values()];
  class TypeTool {
    constructor(r) {
      __privateAdd(this, _TypeTool_instances);
      __publicField(this, "transform");
      /** The raw text descriptor. */
      __publicField(this, "textData");
      /** The raw warp descriptor. */
      __publicField(this, "warpData");
      __privateAdd(this, _engineData);
      r.skip(2);
      this.transform = readTransform(r);
      r.skip(6);
      this.textData = readDescriptor(r);
      r.skip(6);
      this.warpData = readDescriptor(r);
    }
    /**
     * The left edge of the text's frame, in pixels relative to the transform origin (`tx`, `ty`) and
     * before the transform. The frame spans the lines around the anchor point for point text, or the box
     * for paragraph text (it can reach beyond the box to fit the first line; see `boxBounds`).
     * Undefined in files from older Photoshop versions.
     */
    get left() {
      return this.textData.bounds?.Left.value;
    }
    /** See `left`. */
    get top() {
      return this.textData.bounds?.["Top "].value;
    }
    /** See `left`. */
    get right() {
      return this.textData.bounds?.Rght.value;
    }
    /** See `left`. */
    get bottom() {
      return this.textData.bounds?.Btom.value;
    }
    /** The tight bounds of the glyphs, relative to the transform origin like `left`/`top`/`right`/`bottom`. */
    get boundingBox() {
      const box = this.textData.boundingBox;
      return box && { left: box.Left.value, top: box["Top "].value, right: box.Rght.value, bottom: box.Btom.value };
    }
    /**
     * The box of paragraph (box) text, exactly as Photoshop draws it, relative to the transform origin and
     * before the transform like `left`/`top`/`right`/`bottom`. Undefined for text without a box, such as
     * point text. Unlike the frame, it doesn't grow to fit the first line, and older Photoshop versions
     * store it too.
     */
    get boxBounds() {
      const shape = this.engineData.EngineDict.Rendered.Shapes.Children[0].Cookie.Photoshop;
      if (shape.ShapeType !== 1)
        return void 0;
      const [left, top, right, bottom] = shape.BoxBounds;
      return { left, top, right, bottom };
    }
    /**
     * The text content. Paragraphs are separated by `\r`, and line breaks within a paragraph
     * (Shift+Enter) are `\u0003`; neither displays as a new line in HTML or a terminal.
     */
    get text() {
      return this.textData["Txt "];
    }
    /** The parsed EngineData, which holds all styling. Parsed on first access. */
    get engineData() {
      return __privateGet(this, _engineData) ?? __privateSet(this, _engineData, parseEngineData(this.textData.EngineData));
    }
    /** Every font referenced by the text. */
    get fonts() {
      return this.engineData.ResourceDict.FontSet.map((f) => f.Name);
    }
    /**
     * The style of each run of characters, in order. Runs only store what they change from the
     * document's normal style sheet, so the rest comes from that.
     */
    get runs() {
      const styleRun = this.engineData.EngineDict.StyleRun;
      const lengths = [...styleRun.RunLengthArray];
      const total = lengths.reduce((sum, n) => sum + n, 0);
      if (total - this.text.length === 1)
        lengths[lengths.length - 1] -= 1;
      const { FontSet, StyleSheetSet, TheNormalStyleSheet } = this.engineData.ResourceDict;
      const defaults = StyleSheetSet[TheNormalStyleSheet].StyleSheetData;
      return styleRun.RunArray.map((run, i) => {
        const s = { ...defaults, ...run.StyleSheet.StyleSheetData };
        return {
          length: lengths[i] ?? 0,
          font: s.Font === void 0 ? void 0 : FontSet[s.Font]?.Name,
          size: s.FontSize,
          color: s.FillColor ? toRGBA(s.FillColor.Values) : void 0,
          leading: s.AutoLeading === false && s.Leading !== void 0 ? s.Leading : "auto",
          fauxBold: s.FauxBold ?? false,
          fauxItalic: s.FauxItalic ?? false,
          underline: s.Underline ?? false,
          strikethrough: s.Strikethrough ?? false,
          tracking: s.Tracking ?? 0,
          kerning: s.AutoKerning === false ? s.Kerning ?? 0 : "auto",
          baselineShift: s.BaselineShift ?? 0,
          caps: lookup(CAPS, "FontCaps", s.FontCaps ?? 0),
          baseline: lookup(BASELINES, "FontBaseline", s.FontBaseline ?? 0)
        };
      });
    }
    /** Unique font sizes as stored, in pixels before `transform` scales the text. See `pointSizes()`. */
    get sizes() {
      return uniq(this.runs.flatMap((r) => r.size === void 0 ? [] : [r.size]));
    }
    /**
     * Unique font sizes in points, as Photoshop's Character panel shows them: scaled by `transform`
     * and converted at `ppi` pixels per inch (`psd.resources.resolutionInfo.vRes`). Pass 72 for pixels.
     */
    pointSizes(ppi) {
      if (!(ppi > 0))
        throw new Error(`Invalid resolution: ${ppi}`);
      return this.sizes.map((size) => size * __privateGet(this, _TypeTool_instances, scale_get) * 72 / ppi);
    }
    /** Unique text colors (RGBA). */
    get colors() {
      return uniq(this.runs.map((r) => r.color ?? [0, 0, 0, 255]));
    }
    /** Unique explicit leadings (line spacing). */
    get leadings() {
      return uniq(this.runs.flatMap((r) => r.leading === "auto" ? [] : [r.leading]));
    }
    /** The alignment of each paragraph. */
    get alignment() {
      const { ParagraphSheetSet, TheNormalParagraphSheet } = this.engineData.ResourceDict;
      const defaults = ParagraphSheetSet[TheNormalParagraphSheet].Properties;
      return this.engineData.EngineDict.ParagraphRun.RunArray.map(
        // Photoshop leaves Justification out of the normal sheet when it's 0 (left).
        (p) => ALIGNMENTS[Math.min(p.ParagraphSheet.Properties.Justification ?? defaults.Justification ?? 0, 3)]
      );
    }
    /** CSS for the first style run. Fonts may include Photoshop-internal names. */
    toCSS() {
      const definition = {
        "font-family": this.fonts.join(", "),
        "font-size": this.sizes[0] === void 0 ? void 0 : `${this.sizes[0] * __privateGet(this, _TypeTool_instances, scale_get)}px`,
        color: `rgba(${this.colors[0].join(", ")})`,
        "text-align": this.alignment[0]
      };
      return Object.entries(definition).filter(([, v]) => v !== void 0).map(([k, v]) => `${k}: ${v};`).join("\n");
    }
    toJSON() {
      return {
        text: this.text,
        font: {
          name: this.fonts[0],
          names: this.fonts,
          sizes: this.sizes,
          colors: this.colors,
          alignment: this.alignment,
          leadings: this.leadings
        },
        runs: this.runs,
        left: this.left,
        top: this.top,
        right: this.right,
        bottom: this.bottom,
        boundingBox: this.boundingBox,
        boxBounds: this.boxBounds,
        transform: this.transform
      };
    }
  }
  _engineData = new WeakMap();
  _TypeTool_instances = new WeakSet();
  scale_get = function() {
    return Math.hypot(this.transform.yx, this.transform.yy);
  };
  function readLegacyTypeTool(r) {
    r.skip(2);
    const transform2 = readTransform(r);
    r.skip(2);
    const faces = Array.from({ length: r.int16() }, () => ({
      mark: r.int16(),
      fontType: r.int32(),
      fontName: r.pascal(),
      fontFamilyName: r.pascal(),
      fontStyleName: r.pascal(),
      script: r.int16(),
      vector: Array.from({ length: r.int32() }, () => r.int32())
    }));
    const styles = Array.from({ length: r.int16() }, () => {
      const style = {
        mark: r.int16(),
        faceMark: r.int16(),
        size: r.int32(),
        tracking: r.int32(),
        kerning: r.int32(),
        leading: r.int32(),
        baseShift: r.int32(),
        autoKern: r.bool(),
        rotate: false
      };
      r.skip(1);
      style.rotate = r.bool();
      return style;
    });
    const type = r.int16();
    const scalingFactor = r.int32();
    const characterCount = r.int32();
    const horzPlace = r.int32();
    const vertPlace = r.int32();
    const selectStart = r.int32();
    const selectEnd = r.int32();
    const lines = Array.from({ length: r.int16() }, () => ({
      charCount: r.int32(),
      orientation: r.int16(),
      alignment: r.int16(),
      actualChar: r.int16(),
      style: r.int16()
    }));
    const color = r.spaceColor();
    const antialias = r.bool();
    return {
      transform: transform2,
      faces,
      styles,
      type,
      scalingFactor,
      characterCount,
      horzPlace,
      vertPlace,
      selectStart,
      selectEnd,
      lines,
      color,
      antialias
    };
  }
  const descriptorAfter = (skip) => (r) => {
    r.skip(skip);
    return readDescriptor(r);
  };
  const flag = (r) => r.bool();
  const SECTION_DIVIDER_TYPES = ["other", "open folder", "closed folder", "bounding section divider"];
  const SHEET_COLORS = ["none", "red", "orange", "yellow", "green", "blue", "violet", "gray"];
  const CHANNEL_LETTERS = { RGBColor: ["R", "G", "B"], CMYKColor: ["C", "M", "Y", "K"] };
  const BEVEL_STYLES = ["Outer Bevel", "Inner Bevel", "Emboss", "Pillow Emboss", "Stroke Emboss"];
  function readDivider(r, { length }) {
    const code = r.int32();
    const divider = {
      type: SECTION_DIVIDER_TYPES[code] ?? "other",
      isFolder: code === 1 || code === 2,
      /** Marks the end of a group. */
      isHidden: code === 3,
      /** The group's blend mode key, which overrides the layer record's. */
      blendMode: void 0,
      subType: void 0
    };
    if (length >= 12) {
      r.skip(4);
      divider.blendMode = r.ascii(4);
    }
    if (length >= 16)
      divider.subType = r.int32() === 0 ? "normal" : "scene group";
    return divider;
  }
  const readCurvePoints = (r) => Array.from({ length: r.int16() }, () => ({ output: r.int16(), input: r.int16() }));
  function readCurves(r, { end }) {
    r.skip(3);
    const tag = r.int32();
    const curves = [];
    for (let i = 0; i < 32; i++) {
      if (tag & 1 << i)
        curves.push({ channelIndex: i, points: readCurvePoints(r) });
    }
    if (r.pos < end - 4) {
      if (r.ascii(4) !== "Crv ")
        throw new Error("Malformed extended curves data");
      r.skip(2);
      const count = r.int32();
      return Array.from({ length: count }, () => ({ channelIndex: r.int16(), points: readCurvePoints(r) }));
    }
    return curves;
  }
  function readLevels(r, { end }) {
    r.skip(2);
    const record = () => ({
      inputFloor: r.int16(),
      inputCeiling: r.int16(),
      outputFloor: r.int16(),
      outputCeiling: r.int16(),
      gamma: r.int16() / 100
    });
    const records = Array.from({ length: 29 }, record);
    if (r.pos < end - 4) {
      if (r.ascii(4) !== "Lvls")
        throw new Error("Malformed extended levels data");
      r.skip(2);
      const extra = r.int16() - 29;
      for (let i = 0; i < extra; i++)
        records.push(record());
    }
    return records;
  }
  function readGradientMap(r) {
    r.skip(2);
    const reverse = r.bool();
    const dither = r.bool();
    const name = r.unicode();
    const colorStops = Array.from({ length: r.int16() }, () => {
      const stop = { location: r.int32(), midpoint: r.int32(), color: r.spaceColor() };
      r.skip(2);
      return stop;
    });
    const transparencyStops = Array.from({ length: r.int16() }, () => ({
      location: r.int32(),
      midpoint: r.int32(),
      opacity: r.int16()
    }));
    const map = {
      reverse,
      dither,
      name,
      colorStops,
      transparencyStops,
      interpolation: void 0,
      noise: void 0
    };
    if (r.int16() > 0) {
      map.interpolation = r.int16();
      if (r.int16() >= 32) {
        map.noise = {
          mode: r.int16(),
          randomSeed: r.int32(),
          showingTransparency: r.int16() > 0,
          usingVectorColor: r.int16() > 0,
          roughnessFactor: r.int32(),
          colorModel: r.int16(),
          minimumColor: [0, 0, 0, 0].map(() => r.uint16() >> 8),
          maximumColor: [0, 0, 0, 0].map(() => r.uint16() >> 8)
        };
      }
    }
    return map;
  }
  function readHueSaturation(r) {
    r.skip(2);
    const type = r.uint8() === 0 ? "hue" : "colorization";
    r.skip(1);
    const hsl = () => ({ hue: r.int16(), saturation: r.int16(), lightness: r.int16() });
    const colorization = hsl();
    const master = hsl();
    const ranges = Array.from({ length: 6 }, () => ({
      range: [r.int16(), r.int16(), r.int16(), r.int16()],
      settings: [r.int16(), r.int16(), r.int16()]
    }));
    return { type, colorization, master, ranges };
  }
  function readSelectiveColor(r) {
    r.skip(2);
    const correctionMode = r.int16() === 0 ? "relative" : "absolute";
    r.skip(8);
    const corrections = Array.from({ length: 9 }, () => ({
      cyan: r.int16(),
      magenta: r.int16(),
      yellow: r.int16(),
      black: r.int16()
    }));
    return { correctionMode, corrections };
  }
  function readPhotoFilter(r) {
    const version = r.int16();
    let color;
    if (version === 3) {
      color = { x: r.int32() >> 8, y: r.int32() >> 8, z: r.int32() >> 8 };
    } else if (version === 2) {
      color = { colorSpace: r.int16(), components: [r.int16(), r.int16(), r.int16(), r.int16()] };
    } else {
      throw new Error(`Unsupported photo filter version ${version}`);
    }
    return { color, density: r.int32(), preserveLuminosity: r.bool() };
  }
  function readEffectsLayer(r) {
    r.skip(2);
    const count = r.int16();
    const effects = {};
    const blendKey = () => {
      r.skip(4);
      return r.ascii(4);
    };
    const opacity = () => Math.round(r.uint8() / 255 * 100);
    const fixed = () => r.int32() >> 16;
    function shadow2() {
      const size = r.int32();
      const end = r.pos + size;
      const data = {
        version: r.int32(),
        blur: fixed(),
        intensity: fixed(),
        angle: fixed(),
        distance: fixed(),
        color: r.spaceColor(),
        blendMode: blendKey(),
        enabled: r.bool(),
        useGlobalLight: r.bool(),
        /** Percent. */
        opacity: opacity(),
        nativeColor: void 0
      };
      if (size >= 51)
        data.nativeColor = r.spaceColor();
      r.seek(end);
      return data;
    }
    function glow2(inner) {
      const size = r.int32();
      const end = r.pos + size;
      const data = {
        version: r.int32(),
        blur: fixed(),
        intensity: fixed(),
        color: r.spaceColor(),
        blendMode: blendKey(),
        enabled: r.bool(),
        opacity: opacity(),
        invert: void 0,
        nativeColor: void 0
      };
      if (data.version === 2) {
        if (inner)
          data.invert = r.bool();
        data.nativeColor = r.spaceColor();
      }
      r.seek(end);
      return data;
    }
    function bevel2() {
      const size = r.int32();
      const end = r.pos + size;
      const version = r.int32();
      const angle = fixed();
      const strength = fixed();
      const blur = fixed();
      const highlightBlendMode = blendKey();
      const shadowBlendMode = blendKey();
      const highlightColor = r.spaceColor();
      const shadowColor = r.spaceColor();
      const styleId = r.uint8();
      const data = {
        version,
        angle,
        strength,
        blur,
        highlightBlendMode,
        shadowBlendMode,
        highlightColor,
        shadowColor,
        style: BEVEL_STYLES[styleId - 1],
        highlightOpacity: opacity(),
        shadowOpacity: opacity(),
        enabled: r.bool(),
        useGlobalLight: r.bool(),
        direction: r.uint8() === 0 ? "up" : "down",
        realHighlightColor: void 0,
        realShadowColor: void 0
      };
      if (version === 2) {
        data.realHighlightColor = r.spaceColor();
        data.realShadowColor = r.spaceColor();
      }
      r.seek(end);
      return data;
    }
    function solidFill() {
      const size = r.int32();
      const end = r.pos + size;
      const data = {
        version: r.int32(),
        blendMode: blendKey(),
        color: r.spaceColor(),
        opacity: opacity(),
        enabled: r.bool(),
        nativeColor: r.spaceColor()
      };
      r.seek(end);
      return data;
    }
    for (let i = 0; i < count; i++) {
      const sig = r.ascii(4);
      if (sig !== "8BIM")
        throw new Error(`Bad effects layer signature '${sig}'`);
      const key = r.ascii(4);
      switch (key) {
        case "cmnS": {
          const size = r.int32();
          r.skip(size);
          effects.visible = true;
          break;
        }
        case "dsdw":
          effects.dropShadow = shadow2();
          break;
        case "isdw":
          effects.innerShadow = shadow2();
          break;
        case "oglw":
          effects.outerGlow = glow2(false);
          break;
        case "iglw":
          effects.innerGlow = glow2(true);
          break;
        case "bevl":
          effects.bevel = bevel2();
          break;
        case "sofi":
          effects.solidFill = solidFill();
          break;
        default:
          r.skip(r.int32());
      }
    }
    return effects;
  }
  const corners = (values) => [0, 2, 4, 6].map((i) => ({ x: values[i], y: values[i + 1] }));
  function readPlacedLayer(d) {
    if (d.Trnf?.length !== 8)
      throw new Error("Smart object descriptor has no transform");
    const [topLeft, topRight, , bottomLeft] = corners(d.Trnf);
    const top = { x: topRight.x - topLeft.x, y: topRight.y - topLeft.y };
    const left = { x: bottomLeft.x - topLeft.x, y: bottomLeft.y - topLeft.y };
    const size = { width: d["Sz  "].Wdth, height: d["Sz  "].Hght };
    const flip = Math.sign(top.x * left.y - top.y * left.x) || 1;
    return {
      fileId: d.Idnt,
      page: d.PgNm,
      totalPages: d.totalPages,
      corners: corners(d.Trnf),
      nonAffineCorners: d.nonAffineTransform && corners(d.nonAffineTransform),
      size,
      resolution: d.Rslt.value,
      rotation: Math.atan2(top.y, top.x) * 180 / Math.PI,
      scale: { x: Math.hypot(top.x, top.y) / size.width, y: flip * Math.hypot(left.x, left.y) / size.height },
      data: d
    };
  }
  function readMetadata(r) {
    const metadata = {};
    const count = r.int32();
    for (let i = 0; i < count; i++) {
      r.skip(4);
      const key = r.ascii(4);
      r.skip(4);
      const length = r.int32();
      const end = r.pos + length;
      if (key === "cmls") {
        r.skip(4);
        metadata.layerComp = readDescriptor(r);
      }
      r.seek(end);
    }
    return metadata;
  }
  const LAYER_INFO = {
    artboard: {
      keys: ["artb", "artd", "abdd"],
      parse: (r) => {
        const data = descriptorAfter(4)(r);
        const rect2 = data.artboardRect;
        return { data, coords: { left: rect2["Left"], top: rect2["Top "], right: rect2["Rght"], bottom: rect2["Btom"] } };
      }
    },
    blackWhite: {
      keys: ["blwh"],
      parse: (r) => {
        const d = descriptorAfter(4)(r);
        return {
          red: d["Rd  "],
          yellow: d["Yllw"],
          green: d["Grn "],
          cyan: d["Cyn "],
          blue: d["Bl  "],
          magenta: d["Mgnt"],
          tint: d.useTint,
          tintColor: { red: d.tintColor["Rd  "], green: d.tintColor["Grn "], blue: d.tintColor["Bl  "] },
          presetKind: d.bwPresetKind,
          presetFileName: d.blackAndWhitePresetFileName,
          data: d
        };
      }
    },
    blendClippingElements: { keys: ["clbl"], parse: flag },
    blendInteriorElements: { keys: ["infx"], parse: flag },
    /** Only meaningful with "Use Legacy" checked; otherwise see `contentGenerator`. */
    brightnessContrast: {
      keys: ["brit"],
      parse: (r) => ({ brightness: r.int16(), contrast: r.int16(), meanValue: r.int16(), labColor: r.bool() })
    },
    channelBlendingRestrictions: {
      keys: ["brst"],
      parse: (r, { length, header }) => {
        const channels = Array.from({ length: length / 4 }, () => r.int32());
        const letters = CHANNEL_LETTERS[header.modeName];
        return { channels, letters: letters ? channels.map((c) => letters[c]) : void 0 };
      }
    },
    channelMixer: {
      keys: ["mixr"],
      parse: (r) => {
        r.skip(2);
        const monochrome = r.int16() > 0;
        const channels = Array.from({ length: 4 }, () => ({
          redCyan: r.int16(),
          greenMagenta: r.int16(),
          blueYellow: r.int16(),
          black: r.int16(),
          constant: r.int16()
        }));
        return { monochrome, channels };
      }
    },
    colorBalance: {
      keys: ["blnc"],
      parse: (r) => {
        const range = () => ({ cyanRed: r.int16(), magentaGreen: r.int16(), yellowBlue: r.int16() });
        return { shadows: range(), midtones: range(), highlights: range(), preserveLuminosity: r.int16() > 0 };
      }
    },
    colorLookup: { keys: ["clrL"], parse: descriptorAfter(6) },
    /** Brightness/contrast in Photoshop CS3+. */
    contentGenerator: {
      keys: ["CgEd"],
      parse: (r) => {
        const d = descriptorAfter(4)(r);
        return {
          brightness: d.Brgh,
          contrast: d.Cntr,
          meanValue: d.means,
          labColor: d["Lab "],
          useLegacy: d.useLegacy,
          auto: d.Auto,
          data: d
        };
      }
    },
    curves: { keys: ["curv"], parse: readCurves },
    effectsLayer: { keys: ["lrFX"], parse: readEffectsLayer },
    exposure: {
      keys: ["expA"],
      parse: (r) => {
        r.skip(2);
        return { exposure: r.float32(), offset: r.float32(), gamma: r.float32() };
      }
    },
    /** 0-255. */
    fillOpacity: { keys: ["iOpa"], parse: (r) => r.uint8() },
    gradientFill: { keys: ["GdFl"], parse: descriptorAfter(4) },
    gradientMap: { keys: ["grdm"], parse: readGradientMap },
    hueSaturation: { keys: ["hue2"], parse: readHueSaturation },
    /** Present (and `true`) on invert adjustment layers. */
    invert: { keys: ["nvrt"], parse: () => true },
    knockout: {
      keys: ["knko"],
      parse: (r) => {
        const value = r.uint8();
        return { enabled: value > 0, mode: value === 1 ? "shallow" : value === 2 ? "deep" : void 0 };
      }
    },
    layerId: { keys: ["lyid"], parse: (r) => r.int32() },
    layerMaskAsGlobalMask: { keys: ["lmgm"], parse: flag },
    /** Minimum Photoshop version needed to read the layer, times 10 (70 = 7.0). */
    layerVersion: { keys: ["lyvr"], parse: (r) => r.int32() },
    layerNameSource: { keys: ["lnsr"], parse: (r) => r.ascii(4) },
    legacyTypeTool: { keys: ["tySh"], parse: readLegacyTypeTool },
    levels: { keys: ["levl"], parse: readLevels },
    locked: {
      keys: ["lspf"],
      parse: (r) => {
        const value = r.int32();
        const all = value === -2147483648;
        const locked = {
          transparency: all || (value & 1) > 0,
          composite: all || (value & 2) > 0,
          position: all || (value & 4) > 0,
          all: false
        };
        locked.all = locked.transparency && locked.composite && locked.position;
        return locked;
      }
    },
    metadata: { keys: ["shmd"], parse: readMetadata },
    /** The Unicode layer name. */
    name: { keys: ["luni"], parse: (r) => r.unicode() },
    /** Group markers in files that lack `sectionDivider`. */
    nestedSectionDivider: {
      keys: ["lsdk"],
      parse: (r) => {
        const code = r.int32();
        return { isFolder: code === 1 || code === 2, isHidden: code === 3 };
      }
    },
    /** Layer styles (drop shadow, stroke, etc.). Photoshop stores a group's styles in `lfxs`. */
    objectEffects: { keys: ["lfx2", "lmfx", "lfxs"], parse: (r) => readLayerStyles(descriptorAfter(8)(r)) },
    patternFill: { keys: ["PtFl"], parse: descriptorAfter(4) },
    photoFilter: { keys: ["phfl"], parse: readPhotoFilter },
    /** Smart object data: its normalized source and placement, with the raw descriptor as `data`. */
    placedLayer: { keys: ["SoLd", "SoLE"], parse: (r) => readPlacedLayer(descriptorAfter(12)(r)) },
    posterize: { keys: ["post"], parse: (r) => r.int16() },
    referencePoint: { keys: ["fxrp"], parse: (r) => ({ x: r.float64(), y: r.float64() }) },
    sectionDivider: { keys: ["lsct"], parse: readDivider },
    selectiveColor: { keys: ["selc"], parse: readSelectiveColor },
    /** The layer's color label. */
    sheetColor: { keys: ["lclr"], parse: (r) => SHEET_COLORS[r.int16()] ?? "none" },
    solidColor: {
      keys: ["SoCo"],
      parse: (r) => {
        const data = descriptorAfter(4)(r);
        const c = data["Clr "];
        return { r: Math.round(c["Rd  "]), g: Math.round(c["Grn "]), b: Math.round(c["Bl  "]), data };
      }
    },
    threshold: { keys: ["thrs"], parse: (r) => r.int16() },
    transparencyShapesLayer: { keys: ["tsly"], parse: (r) => r.uint8() === 1 },
    typeTool: { keys: ["TySh"], parse: (r) => new TypeTool(r) },
    vectorMask: {
      keys: ["vmsk", "vsms"],
      parse: (r, { length }) => {
        r.skip(4);
        const flags = r.int32();
        return {
          invert: (flags & 1) > 0,
          notLink: (flags & 2) > 0,
          disable: (flags & 4) > 0,
          paths: readPathRecords(r, Math.floor((length - 8) / 26))
        };
      }
    },
    vectorMaskAsGlobalMask: { keys: ["vmgm"], parse: flag },
    /** Live shape properties: `shapes`, one per shape in the layer, and the raw descriptor as `data`. */
    vectorOrigination: { keys: ["vogk"], parse: (r) => readVectorOrigination(descriptorAfter(8)(r)) },
    /** A shape layer's stroke, and whether its fill and stroke are shown, with the raw descriptor as `data`. */
    vectorStroke: { keys: ["vstk"], parse: (r) => readVectorStroke(descriptorAfter(4)(r)) },
    /** A shape layer's fill: its `color`, `gradient` or `pattern`, with the raw descriptor as `data`. */
    vectorStrokeContent: { keys: ["vscg"], parse: (r) => readVectorFill(descriptorAfter(8)(r)) },
    vibrance: {
      keys: ["vibA"],
      parse: (r) => {
        const data = descriptorAfter(4)(r);
        return { vibrance: data.vibrance, saturation: data["Strt"], data };
      }
    }
  };
  const BY_KEY = new Map(Object.entries(LAYER_INFO).flatMap(([name, { keys, parse }]) => keys.map((key) => [key, [name, parse]])));
  function createLayerInfo(reader, blocks, header) {
    const info = {};
    for (const block of blocks) {
      const entry = BY_KEY.get(block.key);
      if (!entry || Object.hasOwn(info, entry[0]))
        continue;
      const [name, parse] = entry;
      let value;
      let parsed = false;
      Object.defineProperty(info, name, {
        enumerable: true,
        get() {
          if (!parsed) {
            value = parse(reader.at(block.offset), { header, length: block.length, end: block.offset + block.length });
            parsed = true;
          }
          return value;
        }
      });
    }
    return info;
  }
  const utf16 = new TextDecoder("utf-16be");
  class Reader {
    constructor(bytes, pos = 0) {
      __publicField(this, "bytes");
      __publicField(this, "view");
      __publicField(this, "pos");
      this.bytes = bytes;
      this.view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
      this.pos = pos;
    }
    /** A new reader over the same bytes, positioned at `pos`. */
    at(pos) {
      return new Reader(this.bytes, pos);
    }
    seek(pos) {
      this.pos = pos;
    }
    skip(n) {
      this.pos += n;
    }
    uint8() {
      return this.view.getUint8(this.pos++);
    }
    int8() {
      return this.view.getInt8(this.pos++);
    }
    bool() {
      return this.uint8() !== 0;
    }
    int16() {
      const v = this.view.getInt16(this.pos);
      this.pos += 2;
      return v;
    }
    uint16() {
      const v = this.view.getUint16(this.pos);
      this.pos += 2;
      return v;
    }
    int32() {
      const v = this.view.getInt32(this.pos);
      this.pos += 4;
      return v;
    }
    uint32() {
      const v = this.view.getUint32(this.pos);
      this.pos += 4;
      return v;
    }
    /** 64-bit integer as a Number. Exact up to 2^53, which covers any real file offset. */
    int64() {
      const v = Number(this.view.getBigInt64(this.pos));
      this.pos += 8;
      return v;
    }
    float32() {
      const v = this.view.getFloat32(this.pos);
      this.pos += 4;
      return v;
    }
    float64() {
      const v = this.view.getFloat64(this.pos);
      this.pos += 8;
      return v;
    }
    /** A zero-copy view of the next `n` bytes. */
    bytesView(n) {
      if (this.pos + n > this.bytes.length)
        throw new RangeError(`Read of ${n} bytes at ${this.pos} is out of bounds`);
      const v = this.bytes.subarray(this.pos, this.pos + n);
      this.pos += n;
      return v;
    }
    /** A single-byte (Latin-1) string with NUL characters removed. */
    ascii(n) {
      return String.fromCharCode(...this.bytesView(n)).replaceAll("\0", "");
    }
    /** A Pascal string: a length byte followed by that many characters. */
    pascal() {
      return this.ascii(this.uint8());
    }
    /** A UTF-16BE string of `length` code units, read from a leading uint32 when omitted. */
    unicode(length = this.uint32()) {
      return utf16.decode(this.bytesView(length * 2)).replaceAll("\0", "");
    }
    /** Signed 8.24 fixed-point number used by path records. */
    pathNumber() {
      return this.int32() / (1 << 24);
    }
    /** A color space ID followed by four 16-bit components (reduced to 8 bits). */
    spaceColor() {
      const colorSpace = this.int16();
      const components = [0, 0, 0, 0].map(() => this.uint16() >> 8);
      return { colorSpace, components };
    }
  }
  const pad2 = (n) => n + 1 & -2;
  const BLEND_MODES = {
    norm: "normal",
    dark: "darken",
    lite: "lighten",
    hue: "hue",
    sat: "saturation",
    colr: "color",
    lum: "luminosity",
    mul: "multiply",
    scrn: "screen",
    diss: "dissolve",
    over: "overlay",
    hLit: "hard_light",
    sLit: "soft_light",
    diff: "difference",
    smud: "exclusion",
    div: "color_dodge",
    idiv: "color_burn",
    lbrn: "linear_burn",
    lddg: "linear_dodge",
    vLit: "vivid_light",
    lLit: "linear_light",
    pLit: "pin_light",
    hMix: "hard_mix",
    pass: "passthru",
    dkCl: "darker_color",
    lgCl: "lighter_color",
    fsub: "subtract",
    fdiv: "divide"
  };
  const blendModeName = (key) => BLEND_MODES[key.trim()];
  const ADJUSTMENT_KEYS$1 = ["brit", "CgEd", "levl", "curv", "expA", "vibA", "hue ", "hue2", "blnc", "blwh", "phfl", "mixr", "clrL", "nvrt", "post", "thrs", "selc", "grdm"];
  const FILL_KEYS = ["SoCo", "GdFl", "PtFl"];
  const BIG_KEYS = /* @__PURE__ */ new Set(["LMsk", "Lr16", "Lr32", "Layr", "Mt16", "Mt32", "Mtrn", "Alph", "FMsk", "lnk2", "lnk3", "lnkE", "FEid", "FXid", "PxSD"]);
  const readBlockLength = (r, header, key) => header.isBig && BIG_KEYS.has(key) ? r.int64() : r.uint32();
  class Layer {
    constructor(r, header, resources) {
      __publicField(this, "header");
      __publicField(this, "top");
      __publicField(this, "left");
      __publicField(this, "bottom");
      __publicField(this, "right");
      __publicField(this, "channels", []);
      /** The raw 4-character blend mode key, e.g. `norm`. */
      __publicField(this, "blendKey");
      /** 0-255. */
      __publicField(this, "opacity");
      /** Clipped to the layer below it. */
      __publicField(this, "clipped");
      __publicField(this, "flags");
      __publicField(this, "mask");
      __publicField(this, "blendingRanges");
      /** The pre-Photoshop 5 name. Prefer `name`. */
      __publicField(this, "legacyName");
      /** Every tagged block key in this layer, including ones this library can't parse. */
      __publicField(this, "infoBlocks", []);
      /** Parsed additional layer information, keyed by name. Each block is parsed on first access. */
      __publicField(this, "info");
      __privateAdd(this, _reader3);
      __privateAdd(this, _resources3);
      __privateAdd(this, _image);
      this.header = header;
      __privateSet(this, _reader3, r);
      __privateSet(this, _resources3, resources);
      this.top = r.int32();
      this.left = r.int32();
      this.bottom = r.int32();
      this.right = r.int32();
      const channelCount = r.uint16();
      for (let i = 0; i < channelCount; i++) {
        this.channels.push({ id: r.int16(), length: header.isBig ? r.int64() : r.uint32(), offset: 0 });
      }
      r.skip(4);
      this.blendKey = r.ascii(4);
      this.opacity = r.uint8();
      this.clipped = r.uint8() === 1;
      this.flags = r.uint8();
      r.skip(1);
      const extraLength = r.uint32();
      const end = r.pos + extraLength;
      this.mask = readMask(r, this.channels.some((c) => c.id === -3));
      this.blendingRanges = readBlendingRanges(r);
      const nameLength = (r.uint8() + 4 & -4) - 1;
      this.legacyName = r.ascii(nameLength);
      while (r.pos < end) {
        r.skip(4);
        const key = r.ascii(4);
        const length = pad2(readBlockLength(r, header, key));
        this.infoBlocks.push({ key, offset: r.pos, length });
        r.skip(length);
      }
      r.seek(end);
      this.info = createLayerInfo(r, this.infoBlocks, header);
    }
    get width() {
      return this.right - this.left;
    }
    get height() {
      return this.bottom - this.top;
    }
    get name() {
      return this.info.name ?? this.legacyName;
    }
    /** The layer's unique ID, if the file has one. */
    get id() {
      return this.info.layerId;
    }
    get visible() {
      return (this.flags & 2) === 0;
    }
    get blendMode() {
      const dividerMode = this.info.sectionDivider?.blendMode;
      return blendModeName(dividerMode ?? this.blendKey);
    }
    /** 0-255. */
    get fillOpacity() {
      return this.info.fillOpacity ?? 255;
    }
    /** Starts a group (folder) in the flat layer list. */
    get isFolder() {
      const divider = this.info.sectionDivider ?? this.info.nestedSectionDivider;
      return divider ? divider.isFolder : this.name === "<Layer group>";
    }
    /** Ends a group in the flat layer list. */
    get isFolderEnd() {
      const divider = this.info.sectionDivider ?? this.info.nestedSectionDivider;
      return divider ? divider.isHidden : this.name === "</Layer group>";
    }
    /**
     * What the layer is, from the blocks it has, checked in this order:
     *
     * 1. `'group'`: a group's start or end marker, including artboards.
     * 2. `'text'`: has type tool data.
     * 3. `'smartObject'`: has placed layer data, embedded or linked.
     * 4. `'adjustment'`: has adjustment settings (levels, curves...), even if it also has a vector mask.
     * 5. `'shape'`: has a vector mask and fill content. This includes a fill layer with a vector mask,
     *    which is how Photoshop has always stored shapes, so the two can't be told apart.
     * 6. `'fill'`: a solid color, gradient or pattern fill layer.
     * 7. `'pixel'`: anything else, including pixel layers with a vector mask drawn with a shape tool.
     */
    get kind() {
      const has = (...keys) => this.infoBlocks.some((b) => keys.includes(b.key));
      if (this.isFolder || this.isFolderEnd)
        return "group";
      if (has("TySh", "tySh"))
        return "text";
      if (has("SoLd", "SoLE", "PlLd", "plLd"))
        return "smartObject";
      if (has(...ADJUSTMENT_KEYS$1))
        return "adjustment";
      const fill = has(...FILL_KEYS);
      if ((fill || has("vscg")) && has("vmsk", "vsms"))
        return "shape";
      return fill ? "fill" : "pixel";
    }
    /** The layer's pixels. Decoding happens on demand. */
    get image() {
      return __privateGet(this, _image) ?? __privateSet(this, _image, new LayerImage(this, __privateGet(this, _reader3), __privateGet(this, _resources3)));
    }
  }
  _reader3 = new WeakMap();
  _resources3 = new WeakMap();
  _image = new WeakMap();
  function readMask(r, hasRealMask) {
    const size = r.uint32();
    if (size === 0)
      return void 0;
    const end = r.pos + size;
    const top = r.int32();
    const left = r.int32();
    const bottom = r.int32();
    const right = r.int32();
    const defaultColor = r.uint8();
    const flags = r.uint8();
    const params = { density: 1, feather: 0, vectorDensity: 1, vectorFeather: 0 };
    if (flags & 16) {
      if (hasRealMask && size >= 36)
        r.skip(18);
      const present = r.uint8();
      if (present & 1)
        params.density = r.uint8() / 255;
      if (present & 2)
        params.feather = r.float64();
      if (present & 4)
        params.vectorDensity = r.uint8() / 255;
      if (present & 8)
        params.vectorFeather = r.float64();
      if (r.pos > end)
        throw new Error(`Layer mask parameters overrun the ${size} byte mask record`);
    }
    r.seek(end);
    return {
      top,
      left,
      bottom,
      right,
      width: right - left,
      height: bottom - top,
      defaultColor,
      relative: (flags & 1) > 0,
      disabled: (flags & 2) > 0,
      invert: (flags & 4) > 0,
      ...params
    };
  }
  function readBlendingRanges(r) {
    const length = r.uint32();
    if (length === 0)
      return void 0;
    const end = r.pos + length;
    const pair = () => [r.uint8(), r.uint8()];
    const range = () => ({ source: { black: pair(), white: pair() }, dest: { black: pair(), white: pair() } });
    const grey = range();
    const channels = Array.from({ length: (length - 8) / 8 }, range);
    r.seek(end);
    return { grey, channels };
  }
  function readLayerSection(r, header, resources) {
    const section = { layers: [], globalMask: void 0, mergedAlpha: false, infoBlocks: [] };
    const length = header.isBig ? r.int64() : r.uint32();
    const end = r.pos + length;
    if (length === 0)
      return section;
    const readLayers = (infoLength) => {
      const infoEnd = r.pos + infoLength;
      if (infoLength > 0) {
        const count = r.int16();
        if (count < 0)
          section.mergedAlpha = true;
        const layers = Array.from({ length: Math.abs(count) }, () => new Layer(r, header, resources));
        let offset = r.pos;
        for (const layer of layers) {
          for (const channel of layer.channels) {
            channel.offset = offset;
            offset += channel.length;
          }
        }
        section.layers.push(...layers);
      }
      r.seek(infoEnd);
    };
    readLayers(pad2(header.isBig ? r.int64() : r.uint32()));
    section.globalMask = readGlobalMask(r);
    while (r.pos + 12 <= end) {
      if (r.bytes[r.pos] === 0) {
        r.skip(1);
        continue;
      }
      const sig = r.ascii(4);
      if (sig !== "8BIM" && sig !== "8B64")
        break;
      const key = r.ascii(4);
      const blockLength = pad2(readBlockLength(r, header, key));
      const blockEnd = r.pos + blockLength;
      section.infoBlocks.push({ key, offset: r.pos, length: blockLength });
      if (key === `Lr${header.depth}`) {
        section.layers = [];
        readLayers(blockLength);
      } else if (key === "Layr" && section.layers.length === 0) {
        readLayers(blockLength);
      }
      r.seek(blockEnd);
    }
    section.layers.reverse();
    r.seek(end);
    return section;
  }
  function readGlobalMask(r) {
    const length = r.uint32();
    if (length === 0)
      return void 0;
    const end = r.pos + length;
    const mask = {
      overlayColorSpace: r.int16(),
      colorComponents: [0, 0, 0, 0].map(() => r.uint16() >> 8),
      opacity: r.uint16(),
      kind: r.uint8()
    };
    r.seek(end);
    return mask;
  }
  const TYPES = { liFD: "embedded", liFE: "external", liFA: "alias" };
  function readLinkedFiles(r, end) {
    const files = [];
    while (r.pos + 8 <= end) {
      const length = r.int64();
      const next = r.pos + (length + 3 & -4);
      if (r.pos + length > end)
        throw new Error(`Linked file of ${length} bytes overruns its block`);
      const key = r.ascii(4);
      const type = TYPES[key];
      if (!type)
        throw new Error(`Unknown linked file type '${key}'`);
      const version = r.uint32();
      const id = r.pascal();
      const name = r.unicode();
      const fileType = r.ascii(4);
      const creator = r.ascii(4);
      const dataLength = r.int64();
      if (r.bool()) {
        r.skip(4);
        readDescriptor(r);
      }
      const file = { id, name, type, fileType, creator, version };
      if (type === "external") {
        r.skip(4);
        file.location = readDescriptor(r);
        if (version > 3)
          r.skip(16);
        r.skip(8);
        if (version >= 2 && dataLength > 0)
          file.data = r.bytesView(dataLength);
      } else if (type === "embedded") {
        file.data = r.bytesView(dataLength);
      }
      files.push(file);
      r.seek(next);
    }
    return files;
  }
  class BaseNode {
    constructor() {
      __publicField(this, "children", []);
    }
    /** The offset applied by the tree's layer comp. */
    get offset() {
      return { x: 0, y: 0 };
    }
    get top() {
      return this.box.top + this.offset.y;
    }
    get bottom() {
      return this.box.bottom + this.offset.y;
    }
    get left() {
      return this.box.left + this.offset.x;
    }
    get right() {
      return this.box.right + this.offset.x;
    }
    get width() {
      return this.right - this.left;
    }
    get height() {
      return this.bottom - this.top;
    }
    /** Ancestors from the top of the tree down, excluding the root. */
    ancestors() {
      const parent = this.parent;
      return parent && parent.type !== "root" ? [...parent.ancestors(), parent] : [];
    }
    /** Every child of this node's parent, including this node. */
    get siblings() {
      return this.parent?.children ?? [];
    }
    get nextSibling() {
      const siblings = this.siblings;
      return siblings[siblings.findIndex((s) => s === this) + 1];
    }
    get prevSibling() {
      const siblings = this.siblings;
      const index = siblings.findIndex((s) => s === this);
      return index > 0 ? siblings[index - 1] : void 0;
    }
    /** All nodes below this one, depth first. */
    descendants() {
      return this.children.flatMap((c) => [c, ...c.descendants()]);
    }
    /** This node followed by its descendants. */
    subtree() {
      return [this, ...this.descendants()];
    }
    /** 0 for the root. */
    get depth() {
      return this.parent ? this.parent.depth + 1 : 0;
    }
    /** Slash-separated names from the top of the tree, e.g. `Version A/Matte`. */
    get path() {
      return [...this.ancestors().map((n) => n.name), this.name].join("/");
    }
    /**
     * Finds descendants by a path of names, relative to this node. Layer names don't have to be
     * unique, so this always returns an array.
     */
    childrenAtPath(path, { caseSensitive = false } = {}) {
      const [query, ...rest] = Array.isArray(path) ? path : path.split("/").filter(Boolean);
      if (query === void 0)
        return [];
      const normalize2 = (s) => caseSensitive ? s : s.toLowerCase();
      const matches = this.children.filter((c) => normalize2(c.name) === normalize2(query));
      return rest.length === 0 ? matches : matches.flatMap((m) => m.childrenAtPath(rest, { caseSensitive }));
    }
    findById(id) {
      return this.descendants().find((n) => n.id === id);
    }
    /** The union of the non-empty children's bounds, before layer comp offsets. */
    childBounds() {
      const boxes = this.children.filter((c) => !c.isEmpty).map((c) => c.box);
      if (boxes.length === 0)
        return void 0;
      return {
        top: Math.min(...boxes.map((b) => b.top)),
        left: Math.min(...boxes.map((b) => b.left)),
        bottom: Math.max(...boxes.map((b) => b.bottom)),
        right: Math.max(...boxes.map((b) => b.right))
      };
    }
  }
  class LayerBackedNode extends BaseNode {
    constructor(layer, parent) {
      super();
      __privateAdd(this, _LayerBackedNode_instances);
      __publicField(this, "layer");
      __privateAdd(this, _parent);
      this.layer = layer;
      __privateSet(this, _parent, parent);
    }
    get parent() {
      return __privateGet(this, _parent);
    }
    get root() {
      return __privateGet(this, _parent).root;
    }
    get box() {
      const { top, left, bottom, right } = this.layer;
      return { top, left, bottom, right };
    }
    get offset() {
      const comp = this.root.comp;
      return comp && comp.capturedInfo & 2 ? __privateMethod(this, _LayerBackedNode_instances, offsetInComp_fn).call(this, comp.id) : super.offset;
    }
    get name() {
      return this.layer.name;
    }
    get id() {
      return this.layer.id;
    }
    get info() {
      return this.layer.info;
    }
    /** `'group'`, `'text'`, `'shape'`, `'pixel'`... See `Layer.kind` for how it's decided. */
    get kind() {
      return this.layer.kind;
    }
    /** Visible, accounting for clipping masks and the tree's layer comp. */
    get visible() {
      if (this.layer.clipped && this.clippingMask?.visible === false)
        return false;
      const comp = this.root.comp;
      return comp && comp.capturedInfo & 1 ? this.visibleInComp(comp) : this.layer.visible;
    }
    /** 0 to 1. */
    get opacity() {
      return this.layer.opacity / 255;
    }
    /** 0 to 1. */
    get fillOpacity() {
      return this.layer.fillOpacity / 255;
    }
    get blendMode() {
      return this.layer.blendMode;
    }
    /** The node this one is clipped to: the first unclipped sibling below it. */
    get clippingMask() {
      if (!this.layer.clipped)
        return void 0;
      let node = this.nextSibling;
      while (node?.layer.clipped)
        node = node.nextSibling;
      return node;
    }
    get allLocked() {
      return __privateMethod(this, _LayerBackedNode_instances, locked_fn).call(this, "all");
    }
    get positionLocked() {
      return __privateMethod(this, _LayerBackedNode_instances, locked_fn).call(this, "position");
    }
    get compositeLocked() {
      return __privateMethod(this, _LayerBackedNode_instances, locked_fn).call(this, "composite");
    }
    get transparencyLocked() {
      return __privateMethod(this, _LayerBackedNode_instances, locked_fn).call(this, "transparency");
    }
    /** The color label, inherited from the nearest labeled ancestor. */
    get colorLabel() {
      const color = this.layer.info.sheetColor ?? "none";
      return color === "none" && this.parent.type === "group" ? this.parent.colorLabel : color;
    }
    /** Whether this node is visible in the given layer comp. */
    visibleInComp(comp) {
      const id = this.root.findComp(comp).id;
      let visible = true;
      for (const setting of __privateMethod(this, _LayerBackedNode_instances, compSettings_fn).call(this)) {
        if (setting.enab !== void 0)
          visible = setting.enab;
        if (setting.compList.includes(id))
          return visible;
      }
      return false;
    }
    /** This node's bounds in the given layer comp. */
    positionInComp(comp) {
      const { x, y } = __privateMethod(this, _LayerBackedNode_instances, offsetInComp_fn).call(this, this.root.findComp(comp).id);
      const { top, left, bottom, right } = this.box;
      return { top: top + y, left: left + x, bottom: bottom + y, right: right + x };
    }
    toJSON() {
      return {
        type: this.type,
        kind: this.kind,
        id: this.id,
        name: this.name,
        visible: this.visible,
        opacity: this.opacity,
        blendMode: this.blendMode,
        top: this.top,
        left: this.left,
        bottom: this.bottom,
        right: this.right,
        width: this.width,
        height: this.height
      };
    }
  }
  _parent = new WeakMap();
  _LayerBackedNode_instances = new WeakSet();
  // Locks are inherited from ancestors, but Photoshop only stores them on the locked node.
  locked_fn = function(key) {
    var _a;
    if (this.layer.info.locked?.[key])
      return true;
    return this.parent.type === "group" && __privateMethod(_a = this.parent, _LayerBackedNode_instances, locked_fn).call(_a, key);
  };
  offsetInComp_fn = function(id) {
    let x = 0;
    let y = 0;
    for (const setting of __privateMethod(this, _LayerBackedNode_instances, compSettings_fn).call(this)) {
      if (setting.Ofst)
        ({ Hrzn: x, Vrtc: y } = setting.Ofst);
      if (setting.compList.includes(id))
        break;
    }
    return { x, y };
  };
  compSettings_fn = function() {
    return this.layer.info.metadata?.layerComp?.layerSettings ?? [];
  };
  class GroupNode extends LayerBackedNode {
    constructor() {
      super(...arguments);
      __publicField(this, "type", "group");
      __privateAdd(this, _box);
    }
    /** The bounds of the non-empty children, or the group's own bounds if they're all empty. */
    get box() {
      return __privateGet(this, _box) ?? __privateSet(this, _box, this.childBounds() ?? super.box);
    }
    /** Whether the group is expanded in the layers panel. */
    get open() {
      return this.layer.info.sectionDivider?.type === "open folder";
    }
    get isEmpty() {
      return this.children.every((c) => c.isEmpty);
    }
    toJSON() {
      return { ...super.toJSON(), open: this.open, children: this.children.map((c) => c.toJSON()) };
    }
  }
  _box = new WeakMap();
  class LayerNode extends LayerBackedNode {
    constructor() {
      super(...arguments);
      __publicField(this, "type", "layer");
    }
    get image() {
      return this.layer.image;
    }
    /** For smart object layers, the placed file from `psd.linkedFiles`. */
    get linkedFile() {
      const id = this.layer.info.placedLayer?.fileId;
      return id === void 0 ? void 0 : this.root.psd.linkedFiles.find((f) => f.id === id);
    }
    get isEmpty() {
      return this.width === 0 || this.height === 0;
    }
    toJSON() {
      return {
        ...super.toJSON(),
        mask: this.layer.mask,
        text: this.layer.info.typeTool?.toJSON(),
        image: { width: this.layer.width, height: this.layer.height }
      };
    }
  }
  class RootNode extends BaseNode {
    constructor(psd, comp) {
      super();
      __publicField(this, "type", "root");
      __publicField(this, "name", "");
      __publicField(this, "psd");
      /** The layer comp whose visibility and positions this tree shows, if any. See `filterByComp`. */
      __publicField(this, "comp");
      this.psd = psd;
      this.comp = comp;
      let current = this;
      const stack = [];
      for (const layer of psd.layers) {
        if (layer.isFolder) {
          const group = new GroupNode(layer, current);
          current.children.push(group);
          stack.push(current);
          current = group;
        } else if (layer.isFolderEnd) {
          current = stack.pop() ?? current;
        } else {
          current.children.push(new LayerNode(layer, current));
        }
      }
    }
    get parent() {
      return null;
    }
    get root() {
      return this;
    }
    get box() {
      return { top: 0, left: 0, bottom: this.psd.height, right: this.psd.width };
    }
    get visible() {
      return true;
    }
    /** Looks up a layer comp by name or ID. Throws if it doesn't exist. */
    findComp(comp) {
      if (typeof comp === "object")
        return comp;
      const found = this.psd.resources.layerComps.find((c) => typeof comp === "string" ? c.name === comp : c.id === comp);
      if (!found)
        throw new Error(`Layer comp not found: ${comp}`);
      return found;
    }
    /** A new tree with the visibility and positions captured by a layer comp applied. */
    filterByComp(comp) {
      return new RootNode(this.psd, this.findComp(comp));
    }
    toJSON() {
      const { header, resources } = this.psd;
      return {
        children: this.children.map((c) => c.toJSON()),
        document: {
          width: this.width,
          height: this.height,
          depth: header.depth,
          mode: header.modeName,
          resources: {
            layerComps: resources.layerComps,
            guides: resources.guides,
            slices: resources.slices?.slices ?? [],
            resolutionInfo: resources.resolutionInfo
          }
        }
      };
    }
  }
  class Pattern {
    constructor(r) {
      /** The unique ID that pattern fills (`info.patternFill.Ptrn.Idnt`) and layer styles (`pattern.id`) refer to. */
      __publicField(this, "id");
      /** The name. Photoshop's presets have localizable names like `$$$/Presets/Patterns/Water=Water`. */
      __publicField(this, "name");
      __publicField(this, "width");
      __publicField(this, "height");
      /** Color mode ID, as in `psd.header.mode`. */
      __publicField(this, "mode");
      __privateAdd(this, _reader4);
      __privateAdd(this, _colorTable, new Uint8Array(0));
      __privateAdd(this, _planes, []);
      __privateSet(this, _reader4, r);
      const version = r.uint32();
      if (version !== 1)
        throw new Error(`Unsupported pattern version ${version}`);
      this.mode = r.uint32();
      r.skip(4);
      this.name = r.unicode();
      this.id = r.pascal();
      if (this.mode === 2) {
        const table = r.bytesView(768);
        __privateSet(this, _colorTable, new Uint8Array(768));
        for (let i = 0; i < 768; i++)
          __privateGet(this, _colorTable)[i % 3 * 256 + Math.floor(i / 3)] = table[i];
        r.skip(4);
      }
      const listVersion = r.uint32();
      if (listVersion !== 3)
        throw new Error(`Unsupported pattern data version ${listVersion}`);
      r.skip(4);
      const [top, left, bottom, right] = [r.uint32(), r.uint32(), r.uint32(), r.uint32()];
      this.width = right - left;
      this.height = bottom - top;
      const colorSlots = r.uint32();
      for (let slot = 0; slot < colorSlots + 2; slot++) {
        if (r.uint32() === 0)
          continue;
        const length = r.uint32();
        if (length === 0)
          continue;
        const end = r.pos + length;
        const depth = r.uint32();
        const [planeTop, planeLeft, planeBottom, planeRight] = [r.uint32(), r.uint32(), r.uint32(), r.uint32()];
        r.skip(2);
        const compression = r.uint8();
        const id = slot < colorSlots ? __privateGet(this, _planes).length : slot === colorSlots + 1 ? -1 : void 0;
        const [width, height] = [planeRight - planeLeft, planeBottom - planeTop];
        if (id !== void 0)
          __privateGet(this, _planes).push({ id, compression, offset: r.pos, end, depth, width, height });
        r.seek(end);
      }
    }
    /** Decodes the pixels. Each call decodes again. */
    async decode() {
      const planes = __privateGet(this, _planes);
      const depth = planes[0]?.depth;
      if (depth === void 0)
        throw new Error(`Pattern '${this.name}' has no pixel data`);
      for (const p of planes) {
        if (p.depth !== depth || p.width !== this.width || p.height !== this.height) {
          throw new Error(`Pattern '${this.name}' has channels of different sizes or depths`);
        }
      }
      const header = {
        isBig: false,
        // RLE row lengths are 2 bytes even in PSB files
        channels: planes.filter((p) => p.id >= 0).length,
        width: this.width,
        height: this.height,
        depth,
        mode: this.mode,
        modeName: MODES[this.mode] ?? "Unknown",
        colorModeData: __privateGet(this, _colorTable)
      };
      return decodePlanes(__privateGet(this, _reader4), header, planes);
    }
    async toPng() {
      return encodePng(await this.decode());
    }
  }
  _reader4 = new WeakMap();
  _colorTable = new WeakMap();
  _planes = new WeakMap();
  function readPatterns(r, end) {
    const patterns = [];
    while (r.pos + 4 <= end) {
      const length = r.uint32();
      if (r.pos + length > end)
        throw new Error(`Pattern of ${length} bytes overruns its block`);
      patterns.push(new Pattern(r.at(r.pos)));
      r.skip(length + 3 & -4);
    }
    return patterns;
  }
  const RES_UNITS = ["pixel/inch", "pixel/cm"];
  const UNITS = ["in", "cm", "pt", "picas", "columns"];
  const unitName = (names, unit) => names[unit - 1] ?? "unknown";
  class Resources {
    constructor(r, end) {
      __privateAdd(this, _Resources_instances);
      /** Every resource block in the file, by ID. */
      __publicField(this, "blocks", /* @__PURE__ */ new Map());
      __privateAdd(this, _reader5);
      __privateAdd(this, _cache, /* @__PURE__ */ new Map());
      __privateSet(this, _reader5, r);
      while (r.pos < end) {
        r.skip(4);
        const id = r.uint16();
        const nameLength = pad2(r.uint8() + 1) - 1;
        const name = r.ascii(nameLength);
        const size = pad2(r.uint32());
        this.blocks.set(id, { id, name, offset: r.pos, size });
        r.skip(size);
      }
    }
    /** Raw bytes of a resource block. */
    bytes(id) {
      const block = this.blocks.get(id);
      return block && __privateGet(this, _reader5).bytes.subarray(block.offset, block.offset + block.size);
    }
    /** Resource 1065. */
    get layerComps() {
      return __privateMethod(this, _Resources_instances, parse_fn).call(this, 1065, (r) => {
        r.skip(4);
        const list = readDescriptor(r).list ?? [];
        return list.map((c) => ({ id: c.compID, name: c["Nm  "], capturedInfo: c.capturedInfo }));
      }) ?? [];
    }
    /** Resource 1032. */
    get guides() {
      return __privateMethod(this, _Resources_instances, parse_fn).call(this, 1032, (r) => {
        r.skip(12);
        const count = r.int32();
        return Array.from({ length: count }, () => ({
          location: r.int32() / 32,
          direction: r.uint8() === 0 ? "vertical" : "horizontal"
        }));
      }) ?? [];
    }
    /** Resource 1005. */
    get resolutionInfo() {
      return __privateMethod(this, _Resources_instances, parse_fn).call(this, 1005, (r) => {
        const hRes = r.uint32() / 65536;
        const hResUnit = r.uint16();
        const widthUnit = r.uint16();
        const vRes = r.uint32() / 65536;
        const vResUnit = r.uint16();
        const heightUnit = r.uint16();
        return {
          hRes,
          hResUnit,
          hResUnitName: unitName(RES_UNITS, hResUnit),
          widthUnit,
          widthUnitName: unitName(UNITS, widthUnit),
          vRes,
          vResUnit,
          vResUnitName: unitName(RES_UNITS, vResUnit),
          heightUnit,
          heightUnitName: unitName(UNITS, heightUnit)
        };
      });
    }
    /** Resource 1050, normalized to the same shape for every version. */
    get slices() {
      return __privateMethod(this, _Resources_instances, parse_fn).call(this, 1050, readSlices);
    }
    /** Resource 1060, the raw XMP packet. */
    get xmpMetadata() {
      return __privateMethod(this, _Resources_instances, parse_fn).call(this, 1060, (r, block) => new TextDecoder().decode(r.bytesView(block.size)).replace(/\0+$/, ""));
    }
    /** Resource 1025. */
    get workPath() {
      return __privateMethod(this, _Resources_instances, parse_fn).call(this, 1025, (r, block) => readPathRecords(r, Math.floor(block.size / 26)));
    }
    /** Resources 2000-2997. */
    get savedPaths() {
      return [...this.blocks.values()].filter((b) => b.id >= 2e3 && b.id <= 2997).map((b) => ({ id: b.id, name: b.name, records: __privateMethod(this, _Resources_instances, parse_fn).call(this, b.id, (r) => readPathRecords(r, Math.floor(b.size / 26))) }));
    }
    /** Resource 1046: the number of colors in an indexed image's color table. */
    get indexedColorCount() {
      return __privateMethod(this, _Resources_instances, parse_fn).call(this, 1046, (r) => r.uint16());
    }
    /** Resource 1047: the color table index that is transparent in an indexed image. */
    get transparencyIndex() {
      return __privateMethod(this, _Resources_instances, parse_fn).call(this, 1047, (r) => r.uint16());
    }
    /** Resource 1039: the document's ICC color profile. */
    get iccProfile() {
      return __privateMethod(this, _Resources_instances, parse_fn).call(this, 1039, (r, block) => {
        const size = r.view.getUint32(r.pos);
        if (size < 128 || size > block.size)
          throw new Error(`Invalid ICC profile size ${size} in a ${block.size} byte resource`);
        return r.bytesView(size);
      });
    }
    /** Resource 1037: the global light angle in degrees, used by layer styles with `useGlobalLight`. */
    get globalAngle() {
      return __privateMethod(this, _Resources_instances, parse_fn).call(this, 1037, (r) => r.int32());
    }
    /** Resource 1049: the global light altitude in degrees, used by bevels with `useGlobalLight`. */
    get globalAltitude() {
      return __privateMethod(this, _Resources_instances, parse_fn).call(this, 1049, (r) => r.int32());
    }
    /** Resource 1026: the group ID of each layer, ordered top to bottom like `psd.layers`. */
    get layerGroups() {
      return __privateMethod(this, _Resources_instances, parse_fn).call(this, 1026, (r, block) => Array.from({ length: block.size / 2 }, () => r.uint16()).reverse());
    }
  }
  _reader5 = new WeakMap();
  _cache = new WeakMap();
  _Resources_instances = new WeakSet();
  parse_fn = function(id, parse) {
    const key = String(id);
    if (!__privateGet(this, _cache).has(key)) {
      const block = this.blocks.get(id);
      __privateGet(this, _cache).set(key, block && parse(__privateGet(this, _reader5).at(block.offset), block));
    }
    return __privateGet(this, _cache).get(key);
  };
  function readSlices(r) {
    const version = r.int32();
    if (version === 6)
      return readLegacySlices(r);
    if (version !== 7 && version !== 8)
      throw new Error(`Unsupported slices resource version ${version}`);
    r.skip(4);
    const d = readDescriptor(r);
    const bounds = (b) => ({ top: b["Top "], left: b["Left"], bottom: b["Btom"], right: b["Rght"] });
    return {
      version,
      name: d.baseName,
      bounds: bounds(d.bounds),
      slices: d.slices.map((s) => ({
        id: s.sliceID,
        groupId: s.groupID,
        origin: s.origin.value,
        associatedLayerId: null,
        name: s["Nm  "] ?? "",
        type: s.Type.value,
        bounds: bounds(s.bounds),
        url: s.url ?? "",
        target: s.null ?? "",
        message: s.Msge ?? "",
        alt: s.altTag ?? "",
        cellTextIsHtml: s.cellTextIsHTML ?? false,
        cellText: s.cellText ?? "",
        horizontalAlignment: s.horzAlign.value,
        verticalAlignment: s.vertAlign.value,
        color: null,
        outset: { top: s.topOutset, left: s.leftOutset, bottom: s.bottomOutset, right: s.rightOutset }
      }))
    };
  }
  function readLegacySlices(r) {
    const bounds = { top: r.int32(), left: r.int32(), bottom: r.int32(), right: r.int32() };
    const name = r.unicode();
    const count = r.int32();
    const slices = Array.from({ length: count }, () => {
      const id = r.int32();
      const groupId = r.int32();
      const origin = r.int32();
      const associatedLayerId = origin === 1 ? r.int32() : null;
      const name2 = r.unicode();
      const type = r.int32();
      const bounds2 = { left: r.int32(), top: r.int32(), right: r.int32(), bottom: r.int32() };
      const url = r.unicode();
      const target = r.unicode();
      const message = r.unicode();
      const alt = r.unicode();
      const cellTextIsHtml = r.bool();
      const cellText = r.unicode();
      const horizontalAlignment = r.int32();
      const verticalAlignment = r.int32();
      const [a, red, g, b] = [r.uint8(), r.uint8(), r.uint8(), r.uint8()];
      return {
        id,
        groupId,
        origin,
        associatedLayerId,
        name: name2,
        type,
        bounds: bounds2,
        url,
        target,
        message,
        alt,
        cellTextIsHtml,
        cellText,
        horizontalAlignment,
        verticalAlignment,
        color: [red, g, b, a]
      };
    });
    return { version: 6, name, bounds, slices };
  }
  const MODES = [
    "Bitmap",
    "GrayScale",
    "IndexedColor",
    "RGBColor",
    "CMYKColor",
    "HSLColor",
    "HSBColor",
    "Multichannel",
    "Duotone",
    "LabColor",
    "Gray16",
    "RGB48",
    "Lab48",
    "CMYK64",
    "DeepMultichannel",
    "Duotone16"
  ];
  function readHeader(r) {
    const signature = r.ascii(4);
    if (signature !== "8BPS")
      throw new Error(`Invalid file signature '${signature}', expected '8BPS'`);
    const version = r.uint16();
    if (version !== 1 && version !== 2)
      throw new Error(`Unsupported PSD version ${version}`);
    r.skip(6);
    const channels = r.uint16();
    const height = r.uint32();
    const width = r.uint32();
    const depth = r.uint16();
    const mode = r.uint16();
    const colorModeData = r.bytesView(r.uint32());
    return { version, isBig: version === 2, channels, width, height, depth, mode, modeName: MODES[mode] ?? "Unknown", colorModeData };
  }
  class PSD {
    constructor(data) {
      __privateAdd(this, _PSD_instances);
      __publicField(this, "header");
      __privateAdd(this, _reader6);
      __privateAdd(this, _resourcesOffset);
      __privateAdd(this, _layersOffset);
      __privateAdd(this, _imageOffset);
      __privateAdd(this, _resources4);
      __privateAdd(this, _layerSection);
      __privateAdd(this, _image2);
      __privateAdd(this, _tree);
      __privateAdd(this, _patterns);
      __privateAdd(this, _linkedFiles);
      const bytes = ArrayBuffer.isView(data) ? new Uint8Array(data.buffer, data.byteOffset, data.byteLength) : new Uint8Array(data);
      const r = new Reader(bytes);
      __privateSet(this, _reader6, r);
      this.header = readHeader(r);
      __privateSet(this, _resourcesOffset, r.pos);
      r.skip(r.uint32());
      __privateSet(this, _layersOffset, r.pos);
      r.skip(this.header.isBig ? r.int64() : r.uint32());
      __privateSet(this, _imageOffset, r.pos);
      if (__privateGet(this, _imageOffset) > bytes.length)
        throw new Error("File is truncated");
    }
    get width() {
      return this.header.width;
    }
    get height() {
      return this.header.height;
    }
    /** Image resources: layer comps, guides, slices, resolution and more. */
    get resources() {
      if (!__privateGet(this, _resources4)) {
        const r = __privateGet(this, _reader6).at(__privateGet(this, _resourcesOffset));
        const length = r.uint32();
        __privateSet(this, _resources4, new Resources(r, r.pos + length));
      }
      return __privateGet(this, _resources4);
    }
    /** Every layer record from top to bottom, including group dividers. Use `tree` for the hierarchy. */
    get layers() {
      return __privateGet(this, _PSD_instances, layers_get).layers;
    }
    get globalMask() {
      return __privateGet(this, _PSD_instances, layers_get).globalMask;
    }
    /**
     * The patterns used by pattern fills, overlays and strokes, which refer to them by `id`.
     * Pixels are decoded on demand with `pattern.decode()`.
     */
    get patterns() {
      return __privateGet(this, _patterns) ?? __privateSet(this, _patterns, __privateGet(this, _PSD_instances, layers_get).infoBlocks.filter((b) => ["Patt", "Pat2", "Pat3"].includes(b.key)).flatMap((b) => readPatterns(__privateGet(this, _reader6).at(b.offset), b.offset + b.length)));
    }
    /**
     * Files placed as smart objects, embedded or linked. A smart object layer's file is
     * `node.linkedFile`. File contents aren't copied out of the document.
     */
    get linkedFiles() {
      return __privateGet(this, _linkedFiles) ?? __privateSet(this, _linkedFiles, __privateGet(this, _PSD_instances, layers_get).infoBlocks.filter((b) => ["lnk2", "lnk3", "lnkD", "lnkE"].includes(b.key)).flatMap((b) => readLinkedFiles(__privateGet(this, _reader6).at(b.offset), b.offset + b.length)));
    }
    /** The flattened composite image. */
    get image() {
      return __privateGet(this, _image2) ?? __privateSet(this, _image2, new CompositeImage(__privateGet(this, _reader6).at(__privateGet(this, _imageOffset)), this.header, () => this.resources));
    }
    /** The document as a tree of groups and layers. */
    get tree() {
      return __privateGet(this, _tree) ?? __privateSet(this, _tree, new RootNode(this));
    }
  }
  _reader6 = new WeakMap();
  _resourcesOffset = new WeakMap();
  _layersOffset = new WeakMap();
  _imageOffset = new WeakMap();
  _resources4 = new WeakMap();
  _layerSection = new WeakMap();
  _image2 = new WeakMap();
  _tree = new WeakMap();
  _patterns = new WeakMap();
  _linkedFiles = new WeakMap();
  _PSD_instances = new WeakSet();
  layers_get = function() {
    return __privateGet(this, _layerSection) ?? __privateSet(this, _layerSection, readLayerSection(__privateGet(this, _reader6).at(__privateGet(this, _layersOffset)), this.header, () => this.resources));
  };
  const rect = (b) => ({
    left: b.left,
    top: b.top,
    right: b.right,
    bottom: b.bottom
  });
  const rgbToRgba = (c, a = 255) => c ? [c[0], c[1], c[2], a] : [0, 0, 0, a];
  const clampByte$1 = (v) => Math.max(0, Math.min(255, Math.round(v)));
  const enumVal = (v) => typeof v === "string" ? v.trim() : v?.value?.trim();
  const numVal = (v, fallback = 0) => typeof v === "number" ? v : typeof v?.value === "number" ? v.value : fallback;
  const GRADIENT_STYLES = {
    Lnr: "linear",
    Rdl: "radial",
    Angl: "angle",
    Rflc: "reflected",
    Dmnd: "diamond"
  };
  function interpolateStops(colorStops, opacityStops) {
    const cStops = colorStops.length > 0 ? [...colorStops].sort((a, b) => a.location - b.location) : [{ location: 0, color: [0, 0, 0] }];
    const oStops = opacityStops.length > 0 ? [...opacityStops].sort((a, b) => a.location - b.location) : [{ location: 0, opacity: 1 }];
    const locs = Array.from(
      /* @__PURE__ */ new Set([...cStops.map((s) => s.location), ...oStops.map((s) => s.location)])
    ).sort((a, b) => a - b);
    const sampleColor = (t) => {
      if (t <= cStops[0].location) return cStops[0].color ?? [0, 0, 0];
      if (t >= cStops[cStops.length - 1].location)
        return cStops[cStops.length - 1].color ?? [0, 0, 0];
      for (let i = 0; i < cStops.length - 1; i++) {
        const a = cStops[i];
        const b = cStops[i + 1];
        if (t >= a.location && t <= b.location) {
          const span = b.location - a.location;
          const f = span > 0 ? (t - a.location) / span : 0;
          const ca = a.color ?? [0, 0, 0];
          const cb = b.color ?? [0, 0, 0];
          return [
            clampByte$1(ca[0] + (cb[0] - ca[0]) * f),
            clampByte$1(ca[1] + (cb[1] - ca[1]) * f),
            clampByte$1(ca[2] + (cb[2] - ca[2]) * f)
          ];
        }
      }
      return [0, 0, 0];
    };
    const sampleOpacity = (t) => {
      if (t <= oStops[0].location) return oStops[0].opacity;
      if (t >= oStops[oStops.length - 1].location)
        return oStops[oStops.length - 1].opacity;
      for (let i = 0; i < oStops.length - 1; i++) {
        const a = oStops[i];
        const b = oStops[i + 1];
        if (t >= a.location && t <= b.location) {
          const span = b.location - a.location;
          const f = span > 0 ? (t - a.location) / span : 0;
          return a.opacity + (b.opacity - a.opacity) * f;
        }
      }
      return 1;
    };
    return locs.map((pos) => {
      const rgb = sampleColor(pos);
      const alpha = clampByte$1(sampleOpacity(pos) * 255);
      return { position: pos, color: [rgb[0], rgb[1], rgb[2], alpha] };
    });
  }
  function normalizeGradient(g, opts) {
    if (!g) return void 0;
    return {
      style: GRADIENT_STYLES[opts.style ?? "Lnr"] ?? "linear",
      angle: opts.angle ?? 90,
      scale: opts.scale ?? 1,
      reverse: !!opts.reverse,
      stops: interpolateStops(g.colorStops ?? [], g.opacityStops ?? [])
    };
  }
  function normalizeGradientDescriptor(d) {
    if (!d) return void 0;
    const g = d.Grad;
    if (!g) return void 0;
    const clrs = Array.isArray(g.Clrs) ? g.Clrs : [];
    const trns = Array.isArray(g.Trns) ? g.Trns : [];
    const colorStops = clrs.map((s) => ({
      location: (s.Lctn ?? 0) / 4096,
      color: descriptorColor(s["Clr "])
    }));
    const opacityStops = trns.map((s) => ({
      location: (s.Lctn ?? 0) / 4096,
      opacity: numVal(s.Opct, 100) / 100
    }));
    const scl = d["Scl "] !== void 0 ? numVal(d["Scl "], 100) / 100 : 1;
    return {
      style: GRADIENT_STYLES[enumVal(d.Type) ?? "Lnr"] ?? "linear",
      angle: numVal(d.Angl, 90),
      scale: scl,
      reverse: !!d.Rvrs,
      stops: interpolateStops(colorStops, opacityStops)
    };
  }
  function normalizeShapeContent(sc) {
    if (!sc) return { type: "none" };
    if (sc.color) return { type: "solid", color: rgbToRgba(sc.color, 255) };
    if (sc.gradient) {
      const grad = normalizeGradient(sc.gradient, {});
      return grad ? { type: "gradient", gradient: grad } : { type: "none" };
    }
    if (sc.pattern) return { type: "pattern" };
    return { type: "none" };
  }
  function normalizeLayerFill(info) {
    if (info.vectorStrokeContent) {
      const sc = info.vectorStrokeContent;
      if (sc.gradient && sc.data) {
        const grad = normalizeGradientDescriptor(sc.data);
        if (grad) return { type: "gradient", gradient: grad };
      }
      return normalizeShapeContent(sc);
    }
    if (info.solidColor) {
      return {
        type: "solid",
        color: [info.solidColor.r, info.solidColor.g, info.solidColor.b, 255]
      };
    }
    if (info.gradientFill) {
      const grad = normalizeGradientDescriptor(info.gradientFill);
      return grad ? { type: "gradient", gradient: grad } : { type: "none" };
    }
    if (info.patternFill) return { type: "pattern" };
    return { type: "none" };
  }
  function toSvgPaths(records, width, height) {
    if (!records || records.length === 0) return [];
    return pathToSvg(records, width, height).filter((p) => p.operation >= 0 && p.operation <= 3 && p.d.length > 0).map((p) => ({ op: p.operation, d: p.d }));
  }
  function normalizeShape(info, docW, docH) {
    const paths = info.vectorMask ? toSvgPaths(info.vectorMask.paths, docW, docH) : [];
    let primitives;
    const shapes = info.vectorOrigination?.shapes ?? [];
    if (shapes.length === 1 && !shapes[0].invalidated && shapes[0].type && shapes[0].bounds) {
      const s = shapes[0];
      const prim = {
        type: s.type,
        bounds: rect(s.bounds)
      };
      if (s.radii) {
        prim.radii = [s.radii.topLeft, s.radii.topRight, s.radii.bottomRight, s.radii.bottomLeft];
      }
      if (s.line) {
        prim.line = {
          start: { x: s.line.start.x, y: s.line.start.y },
          end: { x: s.line.end.x, y: s.line.end.y },
          weight: s.line.weight
        };
      }
      primitives = [prim];
    }
    const vs = info.vectorStroke;
    let fill = { type: "none" };
    if (!vs || vs.fillEnabled) {
      fill = normalizeLayerFill(info);
    }
    let stroke2;
    if (vs && vs.enabled) {
      let strokeFill;
      if (vs.gradient && vs.data?.strokeStyleContent) {
        const grad = normalizeGradientDescriptor(vs.data.strokeStyleContent);
        strokeFill = grad ? { type: "gradient", gradient: grad } : normalizeShapeContent(vs);
      } else {
        strokeFill = normalizeShapeContent(vs);
      }
      stroke2 = {
        width: vs.width,
        alignment: vs.alignment ?? "center",
        fill: strokeFill,
        opacity: vs.opacity
      };
      if (vs.dashes && vs.dashes.length > 0) stroke2.dashes = [...vs.dashes];
    }
    const out = { paths, fill };
    if (primitives) out.primitives = primitives;
    if (stroke2) out.stroke = stroke2;
    return out;
  }
  const ALIGN_MAP = {
    0: "left",
    1: "right",
    2: "center",
    3: "justify",
    4: "justify-all",
    5: "justify-center",
    6: "justify-right"
  };
  function normalizeText(info) {
    const tt = info.typeTool;
    if (!tt) return void 0;
    const text = tt.text ?? "";
    let offset = 0;
    const runs = [];
    for (const r of tt.runs) {
      const len = r.length ?? 0;
      const start = offset;
      const end = Math.min(text.length, offset + len);
      offset = end;
      runs.push({
        start,
        end,
        font: r.font ?? tt.fonts[0] ?? "",
        size: r.size ?? tt.sizes[0] ?? 12,
        color: r.color ? [r.color[0], r.color[1], r.color[2], r.color[3]] : [0, 0, 0, 255],
        leading: r.leading ?? "auto",
        tracking: r.tracking ?? 0,
        fauxBold: !!r.fauxBold,
        fauxItalic: !!r.fauxItalic,
        underline: !!r.underline,
        strikethrough: !!r.strikethrough,
        caps: r.caps ?? "normal",
        baseline: r.baseline ?? "normal",
        baselineShift: r.baselineShift ?? 0
      });
    }
    if (runs.length === 0 && text.length > 0) {
      runs.push({
        start: 0,
        end: text.length,
        font: tt.fonts[0] ?? "",
        size: tt.sizes[0] ?? 12,
        color: tt.colors[0] ?? [0, 0, 0, 255],
        leading: "auto",
        tracking: 0,
        fauxBold: false,
        fauxItalic: false,
        underline: false,
        strikethrough: false,
        caps: "normal",
        baseline: "normal",
        baselineShift: 0
      });
    }
    const paragraphs = [];
    try {
      const ed = tt.engineData;
      const pRun = ed?.EngineDict?.ParagraphRun;
      const runArr = pRun?.RunArray;
      const lenArr = pRun?.RunLengthArray;
      if (Array.isArray(runArr) && Array.isArray(lenArr) && runArr.length === lenArr.length) {
        let pOff = 0;
        for (let i = 0; i < lenArr.length; i++) {
          const len = lenArr[i] ?? 0;
          const start = pOff;
          const end = Math.min(text.length, pOff + len);
          pOff = end;
          const just = runArr[i]?.ParagraphSheet?.Properties?.Justification;
          const align = typeof just === "number" ? ALIGN_MAP[just] ?? "left" : tt.alignment[paragraphs.length] ?? tt.alignment[0] ?? "left";
          paragraphs.push({ start, end, align });
        }
      }
    } catch {
    }
    if (paragraphs.length === 0) {
      paragraphs.push({
        start: 0,
        end: text.length,
        align: tt.alignment[0] ?? "left"
      });
    }
    const warpStyle = enumVal(tt.warpData?.warpStyle);
    const warped = !!warpStyle && warpStyle !== "warpNone";
    const ornt = enumVal(tt.textData?.Ornt);
    const vertical = ornt === "Vrtc";
    const out = {
      text,
      transform: { ...tt.transform },
      runs,
      paragraphs,
      warped,
      vertical
    };
    if (tt.left !== void 0 && tt.top !== void 0 && tt.right !== void 0 && tt.bottom !== void 0) {
      out.frame = { left: tt.left, top: tt.top, right: tt.right, bottom: tt.bottom };
    }
    if (tt.boxBounds) out.box = rect(tt.boxBounds);
    if (tt.boundingBox) out.bbox = rect(tt.boundingBox);
    return out;
  }
  const STROKE_POS_MAP = {
    InsF: "inside",
    OutF: "outside",
    CtrF: "center"
  };
  const GLOW_SOURCE_MAP = {
    SrcC: "center",
    SrcE: "edge"
  };
  function normalizeEffects(info, globalAngle) {
    const st = info.objectEffects;
    if (!st || !st.enabled) return [];
    const out = [];
    for (const s of st.dropShadows ?? []) {
      if (!s.enabled) continue;
      out.push({
        type: "dropShadow",
        blendMode: s.blendMode ?? "multiply",
        opacity: s.opacity,
        color: rgbToRgba(s.color, 255),
        angle: s.useGlobalLight ? globalAngle : s.angle,
        distance: s.distance,
        size: s.size,
        spread: s.spread
      });
    }
    for (const s of st.innerShadows ?? []) {
      if (!s.enabled) continue;
      out.push({
        type: "innerShadow",
        blendMode: s.blendMode ?? "multiply",
        opacity: s.opacity,
        color: rgbToRgba(s.color, 255),
        angle: s.useGlobalLight ? globalAngle : s.angle,
        distance: s.distance,
        size: s.size,
        choke: s.spread
      });
    }
    for (const g of st.outerGlows ?? []) {
      if (!g.enabled) continue;
      const fx = {
        type: "outerGlow",
        blendMode: g.blendMode ?? "screen",
        opacity: g.opacity,
        size: g.size,
        spread: g.spread
      };
      if (g.color) fx.color = rgbToRgba(g.color, 255);
      if (g.gradient) fx.glowGradient = normalizeGradient(g.gradient, {});
      out.push(fx);
    }
    for (const g of st.innerGlows ?? []) {
      if (!g.enabled) continue;
      const fx = {
        type: "innerGlow",
        blendMode: g.blendMode ?? "screen",
        opacity: g.opacity,
        size: g.size,
        choke: g.spread,
        source: GLOW_SOURCE_MAP[g.source ?? "SrcE"] ?? g.source ?? "edge"
      };
      if (g.color) fx.color = rgbToRgba(g.color, 255);
      if (g.gradient) fx.glowGradient = normalizeGradient(g.gradient, {});
      out.push(fx);
    }
    for (const sk of st.strokes ?? []) {
      if (!sk.enabled) continue;
      const fx = {
        type: "stroke",
        blendMode: sk.blendMode ?? "normal",
        opacity: sk.opacity,
        size: sk.size,
        position: STROKE_POS_MAP[sk.position ?? "OutF"] ?? sk.position ?? "outside"
      };
      if (sk.color) fx.color = rgbToRgba(sk.color, 255);
      if (sk.gradient) {
        fx.gradient = normalizeGradient(sk.gradient, {});
      }
      out.push(fx);
    }
    for (const co of st.colorOverlays ?? []) {
      if (!co.enabled) continue;
      out.push({
        type: "colorOverlay",
        blendMode: co.blendMode ?? "normal",
        opacity: co.opacity,
        color: rgbToRgba(co.color, 255)
      });
    }
    for (const go of st.gradientOverlays ?? []) {
      if (!go.enabled) continue;
      out.push({
        type: "gradientOverlay",
        blendMode: go.blendMode ?? "normal",
        opacity: go.opacity,
        gradient: normalizeGradient(go.gradient, {
          style: go.style,
          angle: go.angle,
          scale: go.scale,
          reverse: go.reverse
        })
      });
    }
    for (const b of st.bevels ?? []) {
      if (!b.enabled) continue;
      out.push({
        type: "bevel",
        blendMode: b.highlight?.blendMode ?? "screen",
        opacity: b.highlight?.opacity ?? 1,
        size: b.size,
        angle: b.useGlobalLight ? globalAngle : b.angle
      });
    }
    for (const sa of st.satins ?? []) {
      if (!sa.enabled) continue;
      out.push({
        type: "satin",
        blendMode: sa.blendMode ?? "multiply",
        opacity: sa.opacity,
        color: rgbToRgba(sa.color, 255),
        angle: sa.angle,
        distance: sa.distance,
        size: sa.size
      });
    }
    for (const po of st.patternOverlays ?? []) {
      if (!po.enabled) continue;
      out.push({
        type: "patternOverlay",
        blendMode: po.blendMode ?? "normal",
        opacity: po.opacity
      });
    }
    return out;
  }
  const ADJUSTMENT_KEYS = [
    "brightnessContrast",
    "contentGenerator",
    "levels",
    "curves",
    "exposure",
    "vibrance",
    "hueSaturation",
    "colorBalance",
    "blackWhite",
    "photoFilter",
    "channelMixer",
    "colorLookup",
    "invert",
    "posterize",
    "threshold",
    "gradientMap",
    "selectiveColor"
  ];
  function detectAdjustment(info) {
    for (const k of ADJUSTMENT_KEYS) {
      if (info[k] !== void 0) return k;
    }
    return "adjustment";
  }
  function normalizeArtboard(info) {
    const ab = info.artboard;
    if (!ab) return void 0;
    const out = { bounds: rect(ab.coords) };
    const bgType = ab.data?.artboardBackgroundType;
    if (bgType === 1) out.background = [255, 255, 255, 255];
    else if (bgType === 2) out.background = [0, 0, 0, 255];
    else if (bgType === 4) {
      const c = descriptorColor(ab.data?.["Clr "]);
      if (c) out.background = [c[0], c[1], c[2], 255];
    }
    return out;
  }
  function detectIccProfile(icc) {
    if (!icc || icc.length === 0) return "";
    const text = new TextDecoder("latin1").decode(icc);
    return /srgb/i.test(text) ? "srgb" : "other";
  }
  function detectHasComposite(psd) {
    if (psd.width <= 0 || psd.height <= 0) return false;
    const ver = psd.resources.bytes(1057);
    if (ver && ver.length >= 5) {
      return ver[4] !== 0;
    }
    return true;
  }
  function normalize(psd) {
    const docW = psd.width;
    const docH = psd.height;
    const dpi = psd.resources.resolutionInfo?.hRes || 72;
    const globalAngle = psd.resources.globalAngle ?? 90;
    let synthId = -1;
    const seenIds = /* @__PURE__ */ new Set();
    const allocId = (raw) => {
      if (raw !== void 0 && !seenIds.has(raw)) {
        seenIds.add(raw);
        return raw;
      }
      while (seenIds.has(synthId)) synthId--;
      seenIds.add(synthId);
      return synthId--;
    };
    const walk = (node) => {
      const info = node.info;
      const isLayer = node.type === "layer";
      const layer = isLayer ? node : null;
      const group = !isLayer ? node : null;
      const hasPixels = !!layer && layer.width > 0 && layer.height > 0 && layer.layer.channels.some((c) => c.length > 0);
      const out = {
        id: allocId(node.id),
        name: node.name,
        kind: node.kind,
        visible: node.layer.visible,
        opacity: node.opacity,
        fillOpacity: node.fillOpacity,
        blendMode: node.blendMode ?? "normal",
        clipped: node.layer.clipped,
        bounds: {
          left: node.left,
          top: node.top,
          right: node.right,
          bottom: node.bottom
        },
        hasPixels,
        effects: normalizeEffects(info, globalAngle)
      };
      if (layer && layer.layer.mask) {
        const m = layer.layer.mask;
        if (!m.disabled && m.width > 0 && m.height > 0) {
          const mask = {
            bounds: rect(m),
            defaultColor: m.defaultColor ? 255 : 0,
            density: m.density,
            feather: m.feather
          };
          out.mask = mask;
        }
      }
      if (node.kind !== "shape" && info.vectorMask && !info.vectorMask.disable && info.vectorMask.paths?.length) {
        const paths = toSvgPaths(info.vectorMask.paths, docW, docH);
        if (paths.length > 0) out.vectorMask = { paths };
      }
      if (node.kind === "text") {
        const t = normalizeText(info);
        if (t) out.text = t;
      } else if (node.kind === "shape") {
        out.shape = normalizeShape(info, docW, docH);
      } else if (node.kind === "fill") {
        out.fill = normalizeLayerFill(info);
      } else if (node.kind === "adjustment") {
        out.adjustment = detectAdjustment(info);
      }
      const ab = normalizeArtboard(info);
      if (ab) out.artboard = ab;
      if (group) {
        out.children = group.children.map(walk);
      }
      return out;
    };
    return {
      width: docW,
      height: docH,
      dpi,
      mode: psd.header.modeName,
      depth: psd.header.depth,
      hasComposite: detectHasComposite(psd),
      iccProfile: detectIccProfile(psd.resources.iccProfile),
      globalAngle,
      layers: psd.tree.children.map(walk)
    };
  }
  const clampByte = (v) => v <= 0 ? 0 : v >= 255 ? 255 : Math.round(v);
  function boxBlurH(src, dst, w, h, r) {
    const iarr = 1 / (r + r + 1);
    for (let y = 0; y < h; y++) {
      const row = y * w;
      let val = src[row] * (r + 1);
      for (let x = 0; x < r; x++) {
        val += src[row + Math.min(x, w - 1)];
      }
      for (let x = 0; x < w; x++) {
        const right = Math.min(w - 1, x + r);
        const left = Math.max(0, x - r - 1);
        if (x > 0) val += src[row + right] - src[row + left];
        else {
          val += src[row + right] - src[row];
        }
        dst[row + x] = val * iarr;
      }
    }
  }
  function boxBlurV(src, dst, w, h, r) {
    const iarr = 1 / (r + r + 1);
    for (let x = 0; x < w; x++) {
      let val = src[x] * (r + 1);
      for (let y = 0; y < r; y++) {
        val += src[Math.min(y, h - 1) * w + x];
      }
      for (let y = 0; y < h; y++) {
        const bot = Math.min(h - 1, y + r);
        const top = Math.max(0, y - r - 1);
        if (y > 0) val += src[bot * w + x] - src[top * w + x];
        else val += src[bot * w + x] - src[x];
        dst[y * w + x] = val * iarr;
      }
    }
  }
  function gaussianBlurGray(buf, w, h, feather) {
    if (feather <= 0 || w <= 0 || h <= 0) return buf;
    const n = 3;
    const wIdeal = Math.sqrt(12 * feather * feather / n + 1);
    let wl = Math.floor(wIdeal);
    if (wl % 2 === 0) wl--;
    const wu = wl + 2;
    const m = Math.round((12 * feather * feather - n * wl * wl - 4 * n * wl - 3 * n) / (-4 * wl - 4));
    let cur = new Float32Array(buf);
    let tmp = new Float32Array(buf.length);
    for (let i = 0; i < n; i++) {
      const size = i < m ? wl : wu;
      const r = Math.max(0, size - 1 >> 1);
      if (r === 0) continue;
      boxBlurH(cur, tmp, w, h, r);
      boxBlurV(tmp, cur, w, h, r);
    }
    return cur;
  }
  function buildMaskBuffer(maskGray, maskInfo, targetBounds) {
    const tw = Math.max(0, targetBounds.right - targetBounds.left);
    const th = Math.max(0, targetBounds.bottom - targetBounds.top);
    const mw = maskInfo.bounds.right - maskInfo.bounds.left;
    const mh = maskInfo.bounds.bottom - maskInfo.bounds.top;
    const pad = maskInfo.feather > 0 ? Math.ceil(maskInfo.feather * 2) : 0;
    const bw = tw + pad * 2;
    const bh = th + pad * 2;
    const buf = new Float32Array(bw * bh);
    buf.fill(maskInfo.defaultColor);
    const bx0 = targetBounds.left - pad;
    const by0 = targetBounds.top - pad;
    for (let y = 0; y < bh; y++) {
      const docY = by0 + y;
      const my = docY - maskInfo.bounds.top;
      if (my < 0 || my >= mh) continue;
      for (let x = 0; x < bw; x++) {
        const docX = bx0 + x;
        const mx = docX - maskInfo.bounds.left;
        if (mx < 0 || mx >= mw) continue;
        buf[y * bw + x] = maskGray[my * mw + mx];
      }
    }
    const blurred = pad > 0 ? gaussianBlurGray(buf, bw, bh, maskInfo.feather) : buf;
    const out = new Float32Array(tw * th);
    const density = Math.max(0, Math.min(1, maskInfo.density));
    for (let y = 0; y < th; y++) {
      for (let x = 0; x < tw; x++) {
        const v = blurred[(y + pad) * bw + (x + pad)];
        out[y * tw + x] = 255 - (255 - v) * density;
      }
    }
    return { width: tw, height: th, data: out };
  }
  function applyPixelMask(rgba, layerBounds, maskGray, maskInfo) {
    const { width, height, data } = buildMaskBuffer(maskGray, maskInfo, layerBounds);
    for (let i = 0; i < width * height; i++) {
      const a = rgba[i * 4 + 3];
      if (a === 0) continue;
      rgba[i * 4 + 3] = clampByte(a * data[i] / 255);
    }
  }
  function renderMaskImage(maskGray, maskInfo, layerBounds) {
    const union = {
      left: Math.min(layerBounds.left, maskInfo.bounds.left),
      top: Math.min(layerBounds.top, maskInfo.bounds.top),
      right: Math.max(layerBounds.right, maskInfo.bounds.right),
      bottom: Math.max(layerBounds.bottom, maskInfo.bounds.bottom)
    };
    const { width, height, data } = buildMaskBuffer(maskGray, maskInfo, union);
    const rgba = new Uint8ClampedArray(width * height * 4);
    for (let i = 0; i < width * height; i++) {
      const v = clampByte(data[i]);
      const o = i * 4;
      rgba[o] = v;
      rgba[o + 1] = v;
      rgba[o + 2] = v;
      rgba[o + 3] = 255;
    }
    return { width, height, bounds: union, data: rgba };
  }
  function applyColorOverlay(rgba, color, opacity) {
    const op = Math.max(0, Math.min(1, opacity * (color[3] / 255)));
    if (op <= 0) return;
    const inv = 1 - op;
    for (let i = 0; i < rgba.length; i += 4) {
      if (rgba[i + 3] === 0) continue;
      rgba[i] = clampByte(rgba[i] * inv + color[0] * op);
      rgba[i + 1] = clampByte(rgba[i + 1] * inv + color[1] * op);
      rgba[i + 2] = clampByte(rgba[i + 2] * inv + color[2] * op);
    }
  }
  function sampleGradient(gradient2, tRaw) {
    let t = Math.max(0, Math.min(1, tRaw));
    if (gradient2.reverse) t = 1 - t;
    const stops = gradient2.stops;
    if (!stops || stops.length === 0) return [0, 0, 0, 255];
    if (t <= stops[0].position) return stops[0].color;
    if (t >= stops[stops.length - 1].position) return stops[stops.length - 1].color;
    for (let i = 0; i < stops.length - 1; i++) {
      const a = stops[i];
      const b = stops[i + 1];
      if (t >= a.position && t <= b.position) {
        const span = b.position - a.position;
        const f = span > 0 ? (t - a.position) / span : 0;
        return [
          clampByte(a.color[0] + (b.color[0] - a.color[0]) * f),
          clampByte(a.color[1] + (b.color[1] - a.color[1]) * f),
          clampByte(a.color[2] + (b.color[2] - a.color[2]) * f),
          clampByte(a.color[3] + (b.color[3] - a.color[3]) * f)
        ];
      }
    }
    return stops[stops.length - 1].color;
  }
  function applyGradientOverlay(rgba, width, height, gradient2, opacity) {
    if (opacity <= 0 || width <= 0 || height <= 0) return;
    const cx = width / 2;
    const cy = height / 2;
    const rad = -gradient2.angle * Math.PI / 180;
    const ux = Math.cos(rad);
    const uy = Math.sin(rad);
    const scale = Math.max(0.01, gradient2.scale || 1);
    const halfSpan = Math.max(1e-6, (Math.abs(ux) * width + Math.abs(uy) * height) / 2 * scale);
    const rMax = Math.max(1e-6, Math.hypot(cx, cy) * scale);
    const dMax = Math.max(1e-6, Math.max(cx, cy) * scale);
    for (let y = 0; y < height; y++) {
      const dy = y + 0.5 - cy;
      for (let x = 0; x < width; x++) {
        const o = (y * width + x) * 4;
        if (rgba[o + 3] === 0) continue;
        const dx = x + 0.5 - cx;
        let t = 0;
        switch (gradient2.style) {
          case "radial":
            t = Math.hypot(dx, dy) / rMax;
            break;
          case "reflected":
            t = Math.abs(dx * ux + dy * uy) / halfSpan;
            break;
          case "diamond":
            t = (Math.abs(dx) + Math.abs(dy)) / dMax;
            break;
          case "angle": {
            let a = Math.atan2(dy, dx) - rad;
            a = (a % (2 * Math.PI) + 2 * Math.PI) % (2 * Math.PI);
            t = a / (2 * Math.PI);
            break;
          }
          default:
            t = (dx * ux + dy * uy) / (2 * halfSpan) + 0.5;
            break;
        }
        const gc = sampleGradient(gradient2, t);
        const op = Math.max(0, Math.min(1, opacity * (gc[3] / 255)));
        const inv = 1 - op;
        rgba[o] = clampByte(rgba[o] * inv + gc[0] * op);
        rgba[o + 1] = clampByte(rgba[o + 1] * inv + gc[1] * op);
        rgba[o + 2] = clampByte(rgba[o + 2] * inv + gc[2] * op);
      }
    }
  }
  function applyFillOpacity(rgba, fillOpacity) {
    if (fillOpacity >= 1) return;
    const f = Math.max(0, fillOpacity);
    for (let i = 3; i < rgba.length; i += 4) {
      rgba[i] = clampByte(rgba[i] * f);
    }
  }
  function toBase64(bytes) {
    let bin = "";
    const chunk2 = 32768;
    for (let i = 0; i < bytes.length; i += chunk2) {
      bin += String.fromCharCode(...bytes.subarray(i, i + chunk2));
    }
    return btoa(bin);
  }
  let currentPsd = null;
  let currentDoc = null;
  const nodeById = /* @__PURE__ */ new Map();
  const metaById = /* @__PURE__ */ new Map();
  function indexLayers(docLayers, treeNodes) {
    for (let i = 0; i < docLayers.length && i < treeNodes.length; i++) {
      const dl = docLayers[i];
      const tn = treeNodes[i];
      metaById.set(dl.id, dl);
      if (tn.type === "layer") {
        nodeById.set(dl.id, tn);
      }
      if (dl.children && tn.type === "group") {
        indexLayers(dl.children, tn.children);
      }
    }
  }
  const psdApi = {
    async open(url) {
      const res = await fetch(url);
      if (!res.ok) throw new Error(`fetch ${url}: HTTP ${res.status}`);
      const buf = await res.arrayBuffer();
      currentPsd = new PSD(buf);
      currentDoc = null;
      nodeById.clear();
      metaById.clear();
      return { ok: true };
    },
    doc() {
      if (!currentPsd) throw new Error("no PSD opened");
      if (!currentDoc) {
        currentDoc = normalize(currentPsd);
        nodeById.clear();
        metaById.clear();
        indexLayers(currentDoc.layers, currentPsd.tree.children);
      }
      return currentDoc;
    },
    async image(id, variant) {
      if (!currentPsd) throw new Error("no PSD opened");
      if (!currentDoc) psdApi.doc();
      const layerNode = nodeById.get(id);
      const meta = metaById.get(id);
      if (!layerNode || !meta) return null;
      if (variant === "mask") {
        if (!meta.mask || !layerNode.image.hasMask) return null;
        const gray = await layerNode.image.decodeMask();
        if (!gray) return null;
        const rendered = renderMaskImage(gray.data, meta.mask, meta.bounds);
        const png2 = await encodePng({ width: rendered.width, height: rendered.height, data: rendered.data });
        return toBase64(png2);
      }
      if (!meta.hasPixels) return null;
      const rgba = await layerNode.image.decode();
      if (rgba.width <= 0 || rgba.height <= 0) return null;
      const bakeLayer = variant === "layer" && (meta.kind === "pixel" || meta.kind === "smartObject");
      if (bakeLayer) {
        if (meta.mask && layerNode.image.hasMask) {
          const gray = await layerNode.image.decodeMask();
          if (gray) applyPixelMask(rgba.data, meta.bounds, gray.data, meta.mask);
        }
        for (const fx of meta.effects) {
          if (fx.type === "colorOverlay" && fx.color) {
            applyColorOverlay(rgba.data, fx.color, fx.opacity);
          } else if (fx.type === "gradientOverlay" && fx.gradient) {
            applyGradientOverlay(rgba.data, rgba.width, rgba.height, fx.gradient, fx.opacity);
          }
        }
        if (meta.fillOpacity < 1) {
          applyFillOpacity(rgba.data, meta.fillOpacity);
        }
      }
      const png = await encodePng({ width: rgba.width, height: rgba.height, data: rgba.data });
      return toBase64(png);
    },
    async composite() {
      if (!currentPsd) throw new Error("no PSD opened");
      if (!currentDoc) psdApi.doc();
      if (!currentDoc?.hasComposite) return null;
      const png = await currentPsd.image.toPng({ embedProfile: false });
      return toBase64(png);
    }
  };
  globalThis.__psd = psdApi;
  exports.psdApi = psdApi;
  Object.defineProperty(exports, Symbol.toStringTag, { value: "Module" });
  return exports;
})({});
