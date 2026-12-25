// The analytics skill's site helper against the real Inertia router: the
// server's flashed events reach the dataLayer once, whatever kind of visit
// brought them.
import { beforeAll, expect, test } from "bun:test";
import { http, router } from "@inertiajs/react";
import { consent, initAnalytics, track, trackSearch, type ServerEvent } from "../../../go/skills/tbtop-cms-analytics/assets/analytics";

const firstPage = window.location.href;

type Pushed = Record<string, unknown>;

const lead = (id: number): ServerEvent => ({
    event: "generate_lead",
    event_id: `lead-${id}`,
    params: { form_id: "contact" },
    server: ["ga4", "meta"],
});

const page = (url: string, flash: Record<string, unknown> = {}) => ({
    component: "Page",
    url,
    props: { errors: {} },
    version: null,
    flash,
    rescuedProps: [],
    rememberedState: {},
});

let next = page("/");

const pushed = (event: string): Pushed[] => (window.dataLayer as Pushed[]).filter((p) => p.event === event);

const visit = (method: "get" | "post", url: string, answer: ReturnType<typeof page>) =>
    new Promise<void>((done) => {
        next = answer;
        router.visit(url, { method, onFinish: () => setTimeout(done, 0) });
    });

beforeAll(async () => {
    window.cmsAnalytics = {
        mode: "gtm",
        gtm: "GTM-TEST",
        skip: [],
        consent: { required: false, cookie: "cms_consent" },
        texts: {},
        state: { decided: true, analytics: true, marketing: true },
    };
    window.dataLayer = [];
    window.history.replaceState(null, "", "/contact");
    http.setClient({
        request: async () => ({ status: 200, data: JSON.stringify(next), headers: { "x-inertia": "true" } }),
    });
    initAnalytics(router);
    // A full-page POST lands with the server's flash on the first page.
    router.init({
        initialPage: page("/contact", { cmsAnalytics: [lead(1)] }),
        resolveComponent: () => ({}),
        swapComponent: async () => {},
    });
    await new Promise((done) => setTimeout(done, 10));
});

test("the first page replays the events flashed with it", () => {
    expect(pushed("generate_lead").map((p) => p.event_id)).toEqual(["lead-1"]);
    expect(pushed("page_view")).toHaveLength(0);
});

test("a form posting back to its own URL replays its lead once", async () => {
    await visit("post", "/contact", page("/contact", { cmsAnalytics: [lead(2)] }));

    const leads = pushed("generate_lead").filter((p) => p.event_id === "lead-2");
    expect(leads).toEqual([{ event: "generate_lead", event_id: "lead-2", cms_server: "ga4,meta", form_id: "contact" }]);
});

test("the site's own flash does not replay the lead again", () => {
    router.flash("toast", "Sent");

    expect(pushed("generate_lead").filter((p) => p.event_id === "lead-2")).toHaveLength(1);
});

test("a visit to another URL sends its page_view and replays once", async () => {
    await visit("post", "/contact", page("/thanks", { cmsAnalytics: [lead(3)] }));

    expect(pushed("generate_lead").filter((p) => p.event_id === "lead-3")).toHaveLength(1);
    expect(pushed("page_view").map((p) => p.page_location)).toEqual(["http://localhost/thanks"]);
});

test("a search sends its term and how many results it found", () => {
    trackSearch("linen shirt", 0);
    trackSearch("scarf");

    expect(pushed("view_search_results").map(({ search_term, results }) => ({ search_term, results }))).toEqual([
        { search_term: "linen shirt", results: 0 },
        { search_term: "scarf", results: undefined },
    ]);
});

test("an event's own params never replace the fields the tags fire on", () => {
    track(
        "sign_up",
        { event: "override", event_id: "bad", cms_server: "none", method: "email" },
        { eventId: "user-1", server: ["ga4"] },
    );

    expect((window.dataLayer as Pushed[]).at(-1)).toEqual({
        event: "sign_up",
        event_id: "user-1",
        cms_server: "ga4",
        method: "email",
    });
});

test("the first page's address goes to the cms once the visitor agrees to marketing, and once only", () => {
    const sent: { url: string; body: unknown }[] = [];
    const original = globalThis.fetch;
    globalThis.fetch = (async (url: string, init: RequestInit) => {
        sent.push({ url, body: JSON.parse(String(init.body)) });

        return new Response(null, { status: 204 });
    }) as unknown as typeof fetch;
    // The page the module loaded on is sent, not the one the visitor is on now.
    window.history.replaceState(null, "", "/elsewhere");
    try {
        consent.update({ analytics: true, marketing: false });
        expect(sent).toHaveLength(0);
        consent.update({ analytics: true, marketing: true });
        consent.update({ analytics: true, marketing: true });
    } finally {
        globalThis.fetch = original;
    }

    expect(sent).toEqual([{ url: "/_cms/sources", body: { url: firstPage, referrer: "" } }]);
});
