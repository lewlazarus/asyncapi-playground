import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import type { SchemaTree } from "../api/types";
import { FormEditor } from "./FormEditor";
import type { Json } from "./model";

function Harness({ schema, initial, onValue }: { schema: SchemaTree; initial: Json; onValue?: (v: Json | undefined) => void }) {
  const [value, setValue] = useState<Json | undefined>(initial);
  return (
    <>
      <FormEditor
        schema={schema}
        value={value}
        onChange={(v) => {
          setValue(v);
          onValue?.(v);
        }}
        errors={new Map()}
        expansion={{ open: true, generation: 0 }}
      />
      <button type="button" onClick={() => setValue({ meta: { replaced: "yes" } })}>
        replace
      </button>
    </>
  );
}

describe("WEB-42a form editing", () => {
  it("keeps a decimal point while a number is typed", async () => {
    const schema: SchemaTree = { type: ["object"], properties: [{ name: "amount", required: true, schema: { type: ["number"] } }] };
    let last: Json | undefined;
    render(<Harness schema={schema} initial={{}} onValue={(v) => (last = v)} />);
    const input = screen.getByLabelText(/amount/);
    await userEvent.type(input, "19.90");
    expect(input).toHaveValue("19.90");
    expect(last).toEqual({ amount: 19.9 });
    await userEvent.clear(input);
    await userEvent.type(input, "0.5");
    expect(input).toHaveValue("0.5");
    expect(last).toEqual({ amount: 0.5 });
  });

  it("shows the right map entries after an array item before it is removed", async () => {
    const schema: SchemaTree = {
      type: ["object"],
      properties: [{
        name: "items", required: true,
        schema: { type: ["array"], items: { type: ["object"], properties: [{ name: "meta", schema: { type: ["object"], additionalProperties: { type: ["string"] } } }] } },
      }],
    };
    let last: Json | undefined;
    render(<Harness schema={schema} initial={{ items: [{ meta: { a: "1" } }, { meta: { b: "2" } }] }} onValue={(v) => (last = v)} />);
    await userEvent.click(screen.getByRole("button", { name: "Remove items[0]" }));
    expect(last).toEqual({ items: [{ meta: { b: "2" } }] });
    expect(screen.getByDisplayValue("b")).toBeInTheDocument();
    expect(screen.queryByDisplayValue("a")).toBeNull();
    // Editing the remaining map keeps its own entries.
    await userEvent.type(screen.getByDisplayValue("2"), "2");
    expect(last).toEqual({ items: [{ meta: { b: "22" } }] });
  });

  it("follows a new value from outside the form", async () => {
    const schema: SchemaTree = { type: ["object"], properties: [{ name: "meta", schema: { type: ["object"], additionalProperties: { type: ["string"] } } }] };
    render(<Harness schema={schema} initial={{ meta: { old: "x" } }} />);
    await userEvent.click(screen.getByRole("button", { name: "replace" }));
    expect(screen.getByDisplayValue("replaced")).toBeInTheDocument();
    expect(screen.queryByDisplayValue("old")).toBeNull();
  });

  it("clears a payload that is a single string to an empty string, not an object", async () => {
    let last: Json | undefined = "start";
    render(<Harness schema={{ type: ["string"] }} initial="abc" onValue={(v) => (last = v)} />);
    await userEvent.clear(screen.getByDisplayValue("abc"));
    expect(last).toBe("");
    expect(within(document.body).queryByText("{}")).toBeNull();
  });
});
