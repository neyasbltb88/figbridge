import { test } from "node:test";
import assert from "node:assert/strict";
import {
  formatMainComponent,
  formatComponentProperties,
  formatExposedInstances,
  formatBoundVariables,
  formatExplicitVariableModes,
  collectInstanceTexts,
  shouldCollapseInstance,
} from "../src/serializers.ts";

test("formatMainComponent includes componentSet and remote when present", () => {
  const mc = formatMainComponent({
    id: "10:2",
    key: "abc",
    name: "Variant=filled",
    parent: { id: "10:1", type: "COMPONENT_SET", name: "Button" },
    remote: true,
  });
  assert.deepEqual(mc, {
    id: "10:2",
    key: "abc",
    name: "Variant=filled",
    componentSetId: "10:1",
    componentSetName: "Button",
    remote: true,
  });

  const standalone = formatMainComponent({ id: "20:1", key: "k", name: "Badge", remote: false });
  assert.deepEqual(standalone, { id: "20:1", key: "k", name: "Badge" });
});

test("formatComponentProperties strips #id suffixes and extracts values", () => {
  const out = formatComponentProperties({
    Variant: { type: "VARIANT", value: "outline" },
    "Label#12:34": { type: "TEXT", value: "Submit" },
    "LeftIcon#12:35": { type: "BOOLEAN", value: true },
  });
  assert.deepEqual(out, {
    Variant: "outline",
    Label: "Submit",
    LeftIcon: true,
  });
});

test("formatExposedInstances formats nested exposed instances", () => {
  const out = formatExposedInstances([
    {
      id: "I1:2;3:4",
      name: "LeadingIcon",
      mainComponent: {
        id: "5:6",
        key: "ic",
        name: "Size=16",
        parent: { id: "5:0", type: "COMPONENT_SET", name: "Icon/Search" },
      },
      componentProperties: { Size: { type: "VARIANT", value: "16" } },
    },
  ]);
  assert.deepEqual(out, [
    {
      id: "I1:2;3:4",
      name: "LeadingIcon",
      mainComponent: { id: "5:6", name: "Size=16", componentSetName: "Icon/Search" },
      componentProperties: { Size: "16" },
    },
  ]);
});

test("formatBoundVariables and formatExplicitVariableModes resolve names", () => {
  const bv = formatBoundVariables(
    {
      fills: [{ type: "VARIABLE_ALIAS", id: "V:1" }],
      itemSpacing: { type: "VARIABLE_ALIAS", id: "V:2" },
    },
    (id) => ({ "V:1": "colors/primary", "V:2": "spacing/md" })[id],
  );
  assert.deepEqual(bv, { fills: "colors/primary", itemSpacing: "spacing/md" });

  const em = formatExplicitVariableModes(
    { "VC:1": "M:2" },
    (colId, modeId) => (colId === "VC:1" && modeId === "M:2" ? { collectionName: "Theme", modeName: "Dark" } : undefined),
  );
  assert.deepEqual(em, { Theme: "Dark" });
});

test("collectInstanceTexts gathers nested TEXT characters by layer name", () => {
  const texts = collectInstanceTexts({
    type: "INSTANCE",
    children: [
      { type: "FRAME", children: [{ type: "TEXT", name: "Label", characters: "Save" }] },
      { type: "TEXT", name: "Hint", characters: "Optional" },
    ],
  });
  assert.deepEqual(texts, { Label: "Save", Hint: "Optional" });
});

test("shouldCollapseInstance respects detail, expandInstances and focus target", () => {
  assert.equal(shouldCollapseInstance("compact", undefined, 1, true), true);
  assert.equal(shouldCollapseInstance("compact", undefined, 0, true), false);
  assert.equal(shouldCollapseInstance("compact", undefined, 0, false), true);
  assert.equal(shouldCollapseInstance("compact", true, 1, true), false);
  assert.equal(shouldCollapseInstance("full", undefined, 1, true), false);
  assert.equal(shouldCollapseInstance("full", false, 0, true), true);
});
