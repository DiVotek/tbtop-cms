import { render } from "@testing-library/react";
import { expect, it, mock } from "bun:test";
import type { ReactNode } from "react";

const props: Record<string, unknown> = {};

const inertia = await import("@inertiajs/react");
mock.module("@inertiajs/react", () => ({
    ...inertia,
    usePage: () => ({ props }),
    Head: ({ title, children }: { title?: string; children?: ReactNode }) => (
        <div data-testid="head" data-title={title}>
            {children}
        </div>
    ),
}));

const { CmsHead } = await import("./CmsHead");

const seo = {
    title: "About us",
    description: "Who we are",
    canonical: "https://example.com/about",
    alternates: [],
    ogLocaleAlternates: [],
    jsonLd: [],
    ogType: "website",
    twitterCard: "summary",
} as unknown as Parameters<typeof CmsHead>[0]["seo"];

it("renders the head from the seo prop", () => {
    delete props.head;
    const { getByTestId } = render(<CmsHead seo={seo} />);

    expect(getByTestId("head").getAttribute("data-title")).toBe("About us");
});

it("leaves the head to a server that ships it as the head prop", () => {
    props.head = ['<title data-inertia="title">About us</title>'];
    const { queryByTestId } = render(<CmsHead seo={seo} />);

    expect(queryByTestId("head")).toBeNull();
});

it("leaves hreflang out on page 2 of an archive, whose alternates are first pages", () => {
    delete props.head;
    const alternates = [
        { locale: "en", url: "https://example.com/about" },
        { locale: "uk", url: "https://example.com/uk/pro-nas" },
    ];
    const hreflangs = (over: Partial<typeof seo>) => {
        // React hoists <link> into the document's head, out of the container.
        const { unmount } = render(<CmsHead seo={{ ...seo, alternates, xDefault: "https://example.com/about", ...over }} />);
        const found = [...document.querySelectorAll('link[rel="alternate"]')].map((link) => link.getAttribute("hreflang"));
        unmount();

        return found;
    };

    expect(hreflangs({})).toEqual(["en", "uk", "x-default"]);
    expect(hreflangs({ paged: true })).toEqual([]);
});
