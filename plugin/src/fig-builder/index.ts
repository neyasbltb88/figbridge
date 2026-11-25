// $fig — the plan-based builder exposed to use_figma scripts. Builds a plan (plan.ts) and
// materializes it (materialize.ts) on `await $fig.done()` or when the script ends.

import type { CallContext } from "../call-context";
import { querySelectorAll } from "../selector";
import { ensurePatched, selectorEnv } from "../runtime-polyfills";
import { FigQueryResult, PlanBuilder, PlanNode, type FigHost } from "./plan.ts";
import { materialize } from "./materialize";

const CREATORS = [
  "frame",
  "autoLayout",
  "rectangle",
  "ellipse",
  "polygon",
  "star",
  "line",
  "vector",
  "text",
  "section",
  "slice",
  "component",
  "page",
  "group",
  "union",
  "subtract",
  "intersect",
  "exclude",
  "variants",
];

const findIn = <T extends { id: string; name: string }>(list: T[] | null, idOrName: string, extra?: (x: T) => boolean) => {
  if (!list) return null;
  const ok = (x: T) => !extra || extra(x);
  return list.find((x) => x.id === idOrName && ok(x)) || list.find((x) => x.name === idOrName && ok(x)) || null;
};

const makeHost = (ctx: CallContext): FigHost => ({
  lookupNode: (id) => {
    if (!ctx.nodes.has(id)) return undefined;
    const n = ctx.nodes.get(id);
    return n ? ensurePatched(n) : null;
  },
  queryReal: (selector, scope) =>
    querySelectorAll((scope || figma.currentPage) as any, selector, selectorEnv).map(ensurePatched),
  findStyle: (nameOrId) => findIn(ctx.styles, nameOrId),
  findCollection: (idOrName) => findIn(ctx.collections, idOrName),
  findVariable: (idOrName, collectionId) =>
    findIn(ctx.variables, idOrName, collectionId ? (v) => v.variableCollectionId === collectionId : undefined),
  materialize: (builder) => materialize(builder),
});

export const createFig = (ctx: CallContext) => {
  const builder = new PlanBuilder(makeHost(ctx));
  const plan = (x: any) => builder.toPlan(x);
  const api: Record<string, any> = {
    get: (idOrNode: any) => builder.get(idOrNode),
    query: (selector: string, scope?: any) => builder.query(selector, scope),
    svg: (svg: string, opts?: any) => builder.createSvg(svg, opts, false),
    svgComponent: (svg: string, opts?: any) => builder.createSvg(svg, opts, true),
    instance: (compRef: any, opts?: any) => builder.createInstance(compRef, opts),
    set: (target: any, props: any) => (target instanceof FigQueryResult ? target.set(props) : plan(target).set(props)),
    delete: (...nodes: any[]) => {
      for (const n of nodes) {
        if (n instanceof FigQueryResult) n.remove();
        else if (n) plan(n).remove();
      }
    },
    move: (target: any, parent: any, index?: number) => plan(target).moveTo(parent, index),
    clone: (target: any, props?: any) => plan(target).clone(props),
    add: (parent: any, ...children: any[]) => plan(parent).add(...children),
    append: (parent: any, ...children: any[]) => plan(parent).add(...children),
    addAt: (parent: any, index: number, child: any) => plan(parent).addAt(index, child),
    replace: (oldNode: any, newNode: any) => plan(oldNode).replace(newNode),
    reorder: (parent: any, children: any[]) => plan(parent).reorderChildren(children),
    gradient: (node: any, type: string, stops: any[], transform?: number[][]) =>
      plan(node).gradient(type, stops, transform),
    image: (node: any, hash: string, scaleMode?: string) => plan(node).image(hash, scaleMode),
    paintStyle: (opts: any) => builder.makeStyle("PAINT", opts),
    textStyle: (opts: any) => builder.makeStyle("TEXT", opts),
    effectStyle: (opts: any) => builder.makeStyle("EFFECT", opts),
    gridStyle: (opts: any) => builder.makeStyle("GRID", opts),
    getStyle: (nameOrId: string) => builder.getStyle(nameOrId),
    varCollection: (opts: any) => builder.varCollection(opts),
    getVarCollection: (idOrName: string) => builder.getVarCollection(idOrName),
    getVar: (idOrName: string) => builder.getVar(idOrName),
    done: () => materialize(builder),
  };
  for (const name of CREATORS) api[name] = (...args: any[]) => builder.create(name, args);
  const fig = Object.freeze(api);
  return {
    fig,
    builder,
    // The end-of-script auto-flush: FigDoneResult when $fig did anything, else null.
    flushIfPending: async () => {
      if (builder.hasPendingWork()) return materialize(builder);
      if (builder.flushedOnce) {
        const r = builder.result;
        return { created: Object.assign({}, r.created), updated: Object.assign({}, r.updated), deleted: Object.assign({}, r.deleted) };
      }
      return null;
    },
  };
};

export { PlanNode };
