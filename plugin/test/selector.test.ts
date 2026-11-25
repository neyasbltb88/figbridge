import { test } from "node:test";
import assert from "node:assert/strict";
import { matchesSelector, parseSelector, querySelectorAll } from "../src/selector.ts";
import { node } from "./helpers.ts";

const build = () => {
  const title = node("TEXT", { name: "Title", characters: "Hello", visible: true, opacity: 1 });
  const body = node("TEXT", { name: "Body copy", characters: "World", visible: false, opacity: 0.5 });
  const icon = node("INSTANCE", { name: "Icon", main: { id: "2:5", name: "Button" } });
  const card = node("FRAME", { name: "Card", fills: [{ type: "SOLID" }, { type: "IMAGE" }] }, [title, body, icon]);
  const other = node("FRAME", { name: "Café \"Menu\" \\Nord" }, [node("RECTANGLE", { name: "Bg" })]);
  const page = node("PAGE", { name: "Page" }, [card, other]);
  return { page, card, title, body, icon, other };
};

const env = { mainComponentOf: (n: any) => n.main };
const names = (list: any[]) => list.map((n) => n.name);

test("type selectors are case-insensitive and * matches any node", () => {
  const { page } = build();
  assert.deepEqual(names(querySelectorAll(page, "text")), ["Title", "Body copy"]);
  assert.equal(querySelectorAll(page, "*").length, 6);
});

test("attribute operators", () => {
  const { page } = build();
  assert.deepEqual(names(querySelectorAll(page, 'FRAME[name="Card"]')), ["Card"]);
  assert.deepEqual(names(querySelectorAll(page, "TEXT[name*=copy]")), ["Body copy"]);
  assert.deepEqual(names(querySelectorAll(page, 'TEXT[name^="Ti"]')), ["Title"]);
  assert.deepEqual(names(querySelectorAll(page, 'TEXT[name$="py"]')), ["Body copy"]);
  assert.deepEqual(names(querySelectorAll(page, "TEXT[visible=false]")), ["Body copy"]);
  assert.deepEqual(names(querySelectorAll(page, "TEXT[opacity=0.5]")), ["Body copy"]);
  assert.deepEqual(names(querySelectorAll(page, 'TEXT[name!="Title"]')), ["Body copy"]);
  assert.deepEqual(names(querySelectorAll(page, 'TEXT[name="title" i]')), ["Title"]);
  assert.deepEqual(names(querySelectorAll(page, "TEXT[characters]")), ["Title", "Body copy"]);
});

test("dot-paths, * index and mainComponent", () => {
  const { page } = build();
  assert.deepEqual(names(querySelectorAll(page, "[fills.1.type=IMAGE]")), ["Card"]);
  assert.deepEqual(names(querySelectorAll(page, "[fills.*.type=SOLID]")), ["Card"]);
  assert.deepEqual(names(querySelectorAll(page, "INSTANCE[mainComponent=2:5]", env)), ["Icon"]);
  assert.deepEqual(names(querySelectorAll(page, 'INSTANCE[mainComponent.name="Button"]', env)), ["Icon"]);
  assert.equal(querySelectorAll(page, "INSTANCE[mainComponent=9:9]", env).length, 0);
});

test("escaped quotes in values", () => {
  const { page } = build();
  assert.deepEqual(names(querySelectorAll(page, String.raw`FRAME[name="Café \"Menu\" \\Nord"]`)), [
    'Café "Menu" \\Nord',
  ]);
});

test("combinators", () => {
  const { page } = build();
  assert.deepEqual(names(querySelectorAll(page, 'FRAME[name="Card"] TEXT')), ["Title", "Body copy"]);
  assert.deepEqual(names(querySelectorAll(page, "PAGE > FRAME")), ["Card", 'Café "Menu" \\Nord']);
  assert.deepEqual(names(querySelectorAll(page, "PAGE > TEXT")), []);
  assert.deepEqual(names(querySelectorAll(page, 'TEXT[name="Title"] + TEXT')), ["Body copy"]);
  assert.deepEqual(names(querySelectorAll(page, 'TEXT[name="Title"] ~ INSTANCE')), ["Icon"]);
  assert.deepEqual(names(querySelectorAll(page, "INSTANCE + TEXT")), []);
});

test("pseudo-classes", () => {
  const { page } = build();
  assert.deepEqual(names(querySelectorAll(page, "FRAME > :first-child")), ["Title", "Bg"]);
  assert.deepEqual(names(querySelectorAll(page, 'FRAME[name="Card"] > :last-child')), ["Icon"]);
  assert.deepEqual(names(querySelectorAll(page, 'FRAME[name="Card"] > :nth-child(2)')), ["Body copy"]);
  assert.deepEqual(names(querySelectorAll(page, 'FRAME[name="Card"] > :nth-child(odd)')), ["Title", "Icon"]);
  assert.deepEqual(names(querySelectorAll(page, 'FRAME[name="Card"] > :nth-child(2n+1)')), ["Title", "Icon"]);
  assert.deepEqual(names(querySelectorAll(page, "TEXT:not([visible=false])")), ["Title"]);
  assert.deepEqual(names(querySelectorAll(page, ":is(INSTANCE, RECTANGLE)")), ["Icon", "Bg"]);
  assert.deepEqual(names(querySelectorAll(page, ":where(TEXT[name^=B])")), ["Body copy"]);
});

test("ids and lists", () => {
  const { page, title, icon } = build();
  assert.deepEqual(querySelectorAll(page, `#${title.id}`), [title]);
  assert.deepEqual(querySelectorAll(page, title.id), [title]);
  assert.deepEqual(names(querySelectorAll(page, `#${title.id}, INSTANCE`)), ["Title", "Icon"]);
  assert.ok(matchesSelector(icon, "INSTANCE, TEXT"));
  assert.ok(!matchesSelector(icon, "TEXT"));
  assert.doesNotThrow(() => parseSelector('#"I1:2;3:4"'));
  assert.doesNotThrow(() => parseSelector("I1:2;3:4"));
});

test("query excludes the root and keeps document order", () => {
  const { card } = build();
  assert.deepEqual(names(querySelectorAll(card, "*")), ["Title", "Body copy", "Icon"]);
  assert.deepEqual(names(querySelectorAll(card, "FRAME")), []);
});

test("findAllWithCriteria is used when every branch names a type", () => {
  const { page, title } = build();
  let criteria: any = null;
  (page as any).findAllWithCriteria = (c: any) => {
    criteria = c;
    return [title];
  };
  assert.deepEqual(querySelectorAll(page, "TEXT"), [title]);
  assert.deepEqual(criteria, { types: ["TEXT"] });
});

test("invalid selectors throw with the position", () => {
  assert.throws(() => parseSelector("FRAME["), /Invalid selector "FRAME\["/);
  assert.throws(() => parseSelector("FRAME:hover"), /unknown pseudo-class ":hover"/);
  assert.throws(() => parseSelector('TEXT[name="x'), /unterminated string/);
  assert.throws(() => parseSelector("FRAME >"), /unexpected end/);
});
