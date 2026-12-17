import { render } from "@testing-library/react";
import { expect, it, mock } from "bun:test";

const props: Record<string, unknown> = {
    render: { root: "$root", elements: { $root: { type: "Fragment", props: {}, children: [] } } },
    seo: { title: "", description: "", alternates: [], ogLocaleAlternates: [], jsonLd: [] },
    isPreview: true,
    cms: { debug: false, strings: { previewBanner: "Чернетка — сторінку не опубліковано." } },
};

const inertia = await import("@inertiajs/react");
mock.module("@inertiajs/react", () => ({
    ...inertia,
    usePage: () => ({ props }),
    Head: () => null,
}));

const { default: CmsPage, DefaultShell } = await import("./CmsPage");

it("shows the draft-preview banner in the text the server translated", () => {
    const { container } = render(<CmsPage />);

    expect(container.textContent).toContain("Чернетка — сторінку не опубліковано.");
    expect(container.textContent).not.toContain("Draft preview");
});

it("shows the error heading when there is no error page to render", () => {
    props.isPreview = false;
    props.page = { id: null, heading: "Page not found" };
    const { container } = render(<CmsPage />);

    expect(container.querySelector("h1")?.textContent).toBe("Page not found");
});

it("leaves the heading of a real page to its blocks", () => {
    props.isPreview = false;
    props.page = { id: 5, heading: "About us" };
    const { container } = render(<CmsPage />);

    expect(container.querySelector("h1")).toBeNull();
});

it("shows the heading of an error page that has no blocks", () => {
    props.isPreview = false;
    props.page = { id: 7, heading: "Page not found" };
    props.path = null;
    const { container } = render(<CmsPage />);

    expect(container.querySelector("h1")?.textContent).toBe("Page not found");
});

it("leaves the heading of an error page with blocks to its blocks", () => {
    props.isPreview = false;
    props.page = { id: 7, heading: "Page not found" };
    props.path = null;
    props.render = { root: "$root", elements: { $root: { type: "Fragment", props: {}, children: ["b1"] }, b1: { type: "Unknown", props: {} } } };
    const { container } = render(<CmsPage />);

    expect(container.querySelector("h1")).toBeNull();
});

it("names the default Shell's menus in the site's language", () => {
    props.cms = { debug: false, locale: "uk", strings: { previewBanner: "" } };
    const links = [{ link: { href: "/", type: "page", label: "Головна" } }];
    const { container } = render(
        <DefaultShell data={{ header_links: links, footer_links: links }}>
            <main />
        </DefaultShell>,
    );

    expect([...container.querySelectorAll("nav")].map((nav) => nav.getAttribute("aria-label"))).toEqual(["Головне меню", "Меню у підвалі"]);
});
