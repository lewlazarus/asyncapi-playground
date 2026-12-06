import type { SchemaTree } from "../api/types";
import { fieldErrors, fits, kindOf, placeMissing, resolve, setIn, typeChip } from "./model";

const str: SchemaTree = { type: ["string"] };
const address: SchemaTree = {
  ref: "#/components/schemas/Address",
  type: ["object"],
  properties: [
    { name: "city", required: true, schema: str },
    { name: "country", required: true, schema: { enum: ["DE", "GB"] } },
  ],
};
const order: SchemaTree = {
  type: ["object"],
  properties: [
    { name: "order_id", required: true, schema: str },
    { name: "address", required: true, schema: { allOf: [address], description: "Where to ship" } },
    { name: "items", schema: { type: ["array"], items: { ref: "#/components/schemas/LineItem", type: ["object"], properties: [{ name: "sku", schema: str }] }, constraints: { minItems: 1 } } },
    { name: "metadata", schema: { type: ["object"], additionalProperties: str } },
    { name: "coupon", required: true, schema: { type: ["string", "null"] } },
    { name: "payment", schema: { oneOf: [{ type: ["object"] }, { type: ["string"] }] } },
    { name: "qty", schema: { type: ["integer"], constraints: { minimum: 1 } } },
  ],
};
const prop = (n: string) => order.properties!.find((p) => p.name === n)!.schema;

describe("WEB-42a form rules", () => {
  it("shows allOf with one $ref as the referenced type", () => {
    const r = resolve(prop("address"));
    expect(r.ref).toBe("#/components/schemas/Address");
    expect(r.description).toBe("Where to ship");
    expect(kindOf(prop("address"))).toBe("object");
    expect(typeChip(prop("address"))).toEqual({ text: "Address · object", named: true });
  });

  it("picks a field kind for each schema", () => {
    expect(kindOf(prop("items"))).toBe("array");
    expect(kindOf(prop("metadata"))).toBe("map");
    expect(kindOf(prop("coupon"))).toBe("string");
    expect(kindOf(prop("payment"))).toBe("json");
    expect(kindOf({ enum: ["a"] })).toBe("enum");
  });

  it("labels types like the design", () => {
    expect(typeChip(prop("items")).text).toBe("LineItem[] · min 1");
    expect(typeChip(prop("metadata")).text).toBe("map[string]string");
    expect(typeChip(prop("coupon")).text).toBe("string | null");
    expect(typeChip(prop("payment")).text).toBe("oneOf · edit as JSON");
    expect(typeChip(prop("qty")).text).toBe("integer · ≥ 1");
  });

  it("leaves out fields set to undefined", () => {
    const v = setIn({ a: "x", b: { c: "y" } }, ["b", "c"], undefined);
    expect(v).toEqual({ a: "x", b: {} });
    expect(setIn(undefined, ["items", 0, "sku"], "S")).toEqual({ items: [{ sku: "S" }] });
    expect(setIn({ items: ["a", "b"] }, ["items", 0], undefined)).toEqual({ items: ["b"] });
  });

  it("keeps hand edits only if they still fit the form", () => {
    expect(fits(order, { order_id: "o", coupon: null, metadata: { k: "v" } })).toBe(true);
    expect(fits(order, { order_id: 5 })).toBe(false);
    expect(fits(order, { unknown: 1 })).toBe(false);
    expect(fits(order, { order_id: "o", address: null })).toBe(false);
    expect(fits(order, { payment: { anything: [1] } })).toBe(true);
  });

  it("puts a missing required property on the field itself", () => {
    const m = fieldErrors([
      { path: "/address", message: "missing property 'city'" },
      { path: "", message: "missing properties 'order_id', 'coupon'" },
      { path: "/qty", message: "minimum: got 0, want 1" },
    ]);
    expect(m.get("/address/city")).toEqual(["Required field"]);
    expect(m.get("/order_id")).toEqual(["Required field"]);
    expect(m.get("/coupon")).toEqual(["Required field"]);
    expect(m.get("/qty")).toEqual(["minimum: got 0, want 1"]);
  });

  it("lists a missing property under the field's own path", () => {
    expect(placeMissing([{ path: "/customer", message: "missing properties 'id', 'email'" }, { path: "/x", message: "bad" }])).toEqual([
      { path: "/customer/id", message: "missing required property" },
      { path: "/customer/email", message: "missing required property" },
      { path: "/x", message: "bad" },
    ]);
  });
});
