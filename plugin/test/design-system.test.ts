import { test } from "node:test";
import assert from "node:assert/strict";
import {
  stripPropId,
  normalizeComponentPropertyDefinitions,
  normalizeSearchQueries,
  rankAndFilter,
  groupComponentsForSearch,
  type RawComponentNode,
} from "../src/design-system.ts";

test("stripPropId removes #nodeId suffix", () => {
  assert.equal(stripPropId("Label#12:34"), "Label");
  assert.equal(stripPropId("LeftIcon#100:200"), "LeftIcon");
  assert.equal(stripPropId("Variant"), "Variant");
});

test("normalizeComponentPropertyDefinitions formats VARIANT, TEXT, BOOLEAN and INSTANCE_SWAP", () => {
  const defs = {
    Variant: {
      type: "VARIANT",
      defaultValue: "filled",
      variantOptions: ["filled", "outline", "subtle"],
    },
    "Label#12:1": {
      type: "TEXT",
      defaultValue: "Button",
    },
    "LeftIcon#12:2": {
      type: "BOOLEAN",
      defaultValue: false,
    },
    "Icon#12:3": {
      type: "INSTANCE_SWAP",
      defaultValue: "12:99",
      preferredValues: [{ type: "COMPONENT", key: "abc123" }],
    },
  };

  const normalized = normalizeComponentPropertyDefinitions(defs);
  assert.deepEqual(normalized, {
    Variant: {
      type: "VARIANT",
      defaultValue: "filled",
      options: ["filled", "outline", "subtle"],
    },
    Label: {
      type: "TEXT",
      defaultValue: "Button",
    },
    LeftIcon: {
      type: "BOOLEAN",
      defaultValue: false,
    },
    Icon: {
      type: "INSTANCE_SWAP",
      defaultValue: "12:99",
      preferredValues: [{ type: "COMPONENT", key: "abc123" }],
    },
  });
});

test("normalizeSearchQueries handles queries[] and shorthand query + flags", () => {
  const fromArray = normalizeSearchQueries({
    queries: [
      { entity: "component", query: " Button " },
      { entity: "variable", query: "dark" },
    ],
    limit: 150,
  });
  assert.deepEqual(fromArray, {
    componentQueries: ["Button"],
    variableQueries: ["dark"],
    styleQueries: [],
    limit: 100,
  });

  const fromShorthand = normalizeSearchQueries({
    query: "input",
    includeStyles: false,
    limit: 10,
  });
  assert.deepEqual(fromShorthand, {
    componentQueries: ["input"],
    variableQueries: ["input"],
    styleQueries: [],
    limit: 10,
  });

  const defaults = normalizeSearchQueries({});
  assert.deepEqual(defaults, {
    componentQueries: [""],
    variableQueries: [""],
    styleQueries: [""],
    limit: 30,
  });
});

test("rankAndFilter ranks exact > prefix > substring > extra and sets truncated", () => {
  const items = [
    { name: "Icon Button", desc: "Action" },
    { name: "Button Group", desc: "Row" },
    { name: "Action", desc: "Contains button inside" },
    { name: "Button", desc: "Primary" },
    { name: "Unrelated", desc: "Nothing" },
  ];

  const res = rankAndFilter(
    items,
    ["button"],
    (i) => ({ name: i.name, extra: [i.desc] }),
    3,
  );
  assert.equal(res.truncated, true);
  assert.deepEqual(
    res.items.map((i) => i.name),
    ["Button", "Button Group", "Icon Button"],
  );
});

test("groupComponentsForSearch groups variants under COMPONENT_SET and includes variant values in search", () => {
  const raw: RawComponentNode[] = [
    {
      id: "10:1",
      key: "set-key",
      type: "COMPONENT_SET",
      name: "Button",
      description: "Clickable button",
      page: { id: "0:1", name: "Components" },
      width: 240,
      height: 100,
      componentPropertyDefinitions: {
        Variant: { type: "VARIANT", defaultValue: "filled", variantOptions: ["filled", "outline"] },
        "Label#10:2": { type: "TEXT", defaultValue: "Click" },
      },
    },
    {
      id: "10:3",
      key: "var-1",
      type: "COMPONENT",
      name: "Variant=filled",
      parentType: "COMPONENT_SET",
      parentId: "10:1",
      page: { id: "0:1", name: "Components" },
      width: 100,
      height: 36,
      variantProperties: { Variant: "filled" },
    },
    {
      id: "10:4",
      key: "var-2",
      type: "COMPONENT",
      name: "Variant=outline",
      parentType: "COMPONENT_SET",
      parentId: "10:1",
      page: { id: "0:1", name: "Components" },
      width: 100,
      height: 36,
      variantProperties: { Variant: "outline" },
    },
    {
      id: "20:1",
      key: "badge-key",
      type: "COMPONENT",
      name: "Badge",
      page: { id: "0:1", name: "Components" },
      width: 60,
      height: 24,
      componentPropertyDefinitions: {},
    },
  ];

  const grouped = groupComponentsForSearch(raw);
  assert.equal(grouped.length, 2);
  assert.equal(grouped[0].entry.type, "COMPONENT_SET");
  assert.equal(grouped[0].entry.variantCount, 2);
  assert.ok(grouped[0].entry.properties.Label);
  assert.equal(grouped[1].entry.type, "COMPONENT");
  assert.equal(grouped[1].entry.name, "Badge");

  const byVariant = rankAndFilter(
    grouped,
    ["outline"],
    (g) => ({ name: g.entry.name, extra: g.searchExtras }),
    10,
  );
  assert.equal(byVariant.items.length, 1);
  assert.equal(byVariant.items[0].entry.name, "Button");
});

test("groupComponentsForSearch keeps a compact set searchable by variant names and property options", () => {
  const raw: RawComponentNode[] = [
    {
      id: "10:1",
      type: "COMPONENT_SET",
      name: "Button",
      page: { id: "0:1", name: "Components" },
      width: 240,
      height: 100,
      variantCount: 2,
      variantNames: ["Variant=filled", "Variant=outline"],
      componentPropertyDefinitions: {
        Variant: { type: "VARIANT", defaultValue: "filled", variantOptions: ["filled", "outline"] },
      },
    },
    {
      id: "20:1",
      type: "COMPONENT",
      name: "Badge",
      page: { id: "0:1", name: "Components" },
      width: 60,
      height: 24,
      componentPropertyDefinitions: {},
    },
  ];

  const grouped = groupComponentsForSearch(raw);
  assert.equal(grouped.length, 2);
  assert.equal(grouped[0].entry.variantCount, 2);

  for (const query of ["outline", "filled", "Variant=outline"]) {
    const res = rankAndFilter(
      grouped,
      [query],
      (g) => ({ name: g.entry.name, extra: g.searchExtras }),
      10,
    );
    assert.equal(res.items.length, 1, query);
    assert.equal(res.items[0].entry.name, "Button", query);
  }
});
