// Stub nodes for unit tests — plain objects shaped like Figma nodes.

let counter = 0;

export type Stub = {
  id: string;
  name: string;
  type: string;
  parent: Stub | null;
  children?: Stub[];
  [key: string]: any;
};

export const node = (type: string, props: Record<string, any> = {}, children?: Stub[]): Stub => {
  counter += 1;
  const n: Stub = Object.assign({ id: `1:${counter}`, name: type, type, parent: null }, props);
  if (children) {
    n.children = children;
    for (const c of children) c.parent = n;
  }
  return n;
};

// A node with Figma-like size handling: resize() records calls and updates width/height.
export const sized = (type: string, props: Record<string, any> = {}) => {
  const calls: string[] = [];
  const n: any = node(type, Object.assign({ width: 100, height: 100 }, props));
  n.calls = calls;
  n.resize = (w: number, h: number) => {
    calls.push(`resize(${w},${h})`);
    n.width = w;
    n.height = h;
  };
  // Record assignment order of selected keys.
  for (const key of ["layoutMode", "fontName", "characters", "layoutSizingHorizontal", "itemSpacing", "fills", "name"]) {
    let value = n[key];
    Object.defineProperty(n, key, {
      get: () => value,
      set: (v) => {
        calls.push(key);
        value = v;
      },
    });
  }
  return n;
};
