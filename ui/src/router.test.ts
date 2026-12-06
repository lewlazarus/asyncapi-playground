import { parseHash, routeHref, type Route } from "./router";

describe("WEB-61 deep links", () => {
  const cases: [string, Route][] = [
    ["", { screen: "playground" }],
    ["#/playground/orders.publishStatus", { screen: "playground", ref: "orders.publishStatus" }],
    ["#/reference/orders/schemas/Order", { screen: "reference", service: "orders", kind: "schemas", id: "Order" }],
    ["#/reference/orders", { screen: "reference", service: "orders", kind: undefined, id: undefined }],
    ["#/explorer?subject=orders.%7BorderId%7D.status", { screen: "explorer", subject: "orders.{orderId}.status" }],
  ];

  it.each(cases)("parses %s", (hash, route) => {
    expect(parseHash(hash)).toEqual(route);
  });

  it.each(cases.slice(1))("round-trips %s", (_, route) => {
    expect(parseHash(routeHref(route))).toEqual(route);
  });

  it("keeps a stray % instead of failing", () => {
    expect(parseHash("#/reference/x/schemas/100%Off")).toEqual({ screen: "reference", service: "x", kind: "schemas", id: "100%Off" });
  });
});
