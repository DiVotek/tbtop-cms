import { act, renderHook } from "@testing-library/react";
import { expect, it } from "bun:test";
import type { ChangeEvent } from "react";
import { useCmsForm } from "./useCmsForm";

const change = (value: string) => ({ target: { value } }) as ChangeEvent<HTMLInputElement>;

it("binds fields and adds a hidden honeypot field", () => {
    const { result } = renderHook(() => useCmsForm({ action: "/_cms/forms/en/1/f", honeypotField: "website" }, { name: "" }));

    expect(result.current.honeypot).toMatchObject({ name: "website", value: "", type: "text", tabIndex: -1 });
    expect(result.current.data).toEqual({ name: "", website: "" });

    act(() => result.current.field("name").onChange(change("Ada")));
    expect(result.current.field("name").value).toBe("Ada");
    expect(result.current.isSent).toBe(false);
    expect(result.current.processing).toBe(false);
});

it("has no honeypot when the cms sets none, and does not post without an action", () => {
    const { result } = renderHook(() => useCmsForm({ action: null, honeypotField: null }, { phone: "" }));

    expect(result.current.honeypot).toBeNull();
    act(() => result.current.submit());
    expect(result.current.processing).toBe(false);
    expect(result.current.isSent).toBe(false);
});
