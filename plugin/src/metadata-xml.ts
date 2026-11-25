// get_metadata with a nodeId — the subtree as XML, the shape Figma's own MCP returns:
// one element per node (tag = type), with id, name, x, y, width, height.
// Pure module (unit-tested with stub nodes).

export type MetadataOptions = { maxDepth?: number; maxNodes?: number };

const escapeAttr = (s: string) =>
  String(s).replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

const round = (v: number) => Math.round(v * 100) / 100;

const tagOf = (type: string) => type.toLowerCase().replace(/_/g, "-");

export const metadataXml = (root: any, options: MetadataOptions = {}) => {
  const maxDepth = options.maxDepth != null ? options.maxDepth : Infinity;
  const maxNodes = options.maxNodes != null ? options.maxNodes : 3000;
  const lines: string[] = [];
  let count = 0;
  let skipped = 0;

  const countAll = (n: any): number =>
    1 + (n.children ? n.children.reduce((sum: number, c: any) => sum + countAll(c), 0) : 0);

  const walk = (node: any, depth: number) => {
    const pad = "  ".repeat(depth);
    if (count >= maxNodes) {
      skipped += countAll(node);
      return;
    }
    count += 1;
    let attrs = `id="${escapeAttr(node.id)}" name="${escapeAttr(node.name)}"`;
    if (typeof node.x === "number") attrs += ` x="${round(node.x)}" y="${round(node.y)}"`;
    if (typeof node.width === "number") attrs += ` width="${round(node.width)}" height="${round(node.height)}"`;
    if (node.visible === false) attrs += ` hidden="true"`;
    const kids = node.children || [];
    const tag = tagOf(node.type);
    if (kids.length === 0) {
      lines.push(`${pad}<${tag} ${attrs} />`);
      return;
    }
    if (depth >= maxDepth) {
      lines.push(`${pad}<${tag} ${attrs} childCount="${kids.length}" />`);
      return;
    }
    lines.push(`${pad}<${tag} ${attrs}>`);
    for (const c of kids) walk(c, depth + 1);
    lines.push(`${pad}</${tag}>`);
  };

  walk(root, 0);
  if (skipped > 0)
    lines.push(`<!-- truncated: ${skipped} more nodes (maxNodes ${maxNodes}); query a deeper nodeId for the rest -->`);
  return lines.join("\n");
};
