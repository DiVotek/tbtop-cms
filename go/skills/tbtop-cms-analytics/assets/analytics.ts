// tbtop cms analytics: the site's half of Settings → Analytics.
//
// The cms writes the tags and window.cmsAnalytics into the root view
// ({{cmsAnalytics}}); this file sends the events the browser sees and the
// ones the server flashed (page.flash.cmsAnalytics), and keeps the visitor's
// consent. Copy it into the site (resources/js/analytics.ts) and call
// initAnalytics(router) once, next to createInertiaApp.
//
// Installed by `skills:install` from the cms module: do not edit the copy in
// .agents/skills, edit the one you copied into the site.

type Params = Record<string, unknown>;

interface Setup {
    mode: "direct" | "gtm";
    ga4?: string;
    pixel?: string;
    gtm?: string;
    skip: string[];
    consent: { required: boolean; cookie: string };
    texts: Record<string, Record<string, string>>;
    state: { decided: boolean; analytics: boolean; marketing: boolean };
}

/** An event the server tracked, as page.flash.cmsAnalytics holds it. */
export interface ServerEvent {
    event: string;
    event_id: string;
    params?: Params;
    /** Where the server already sent it: "ga4", "meta", "sgtm". */
    server: string[];
}

interface Page {
    url: string;
    flash?: Record<string, unknown>;
}

/** The part of Inertia's router this file uses. */
export interface RouterLike {
    on(event: "navigate", callback: (event: CustomEvent<{ page: Page }>) => void): () => void;
    on(event: "flash", callback: (event: CustomEvent<{ flash: Record<string, unknown> }>) => void): () => void;
}

declare global {
    interface Window {
        cmsAnalytics?: Setup;
        dataLayer?: unknown[];
        gtag?: (...args: unknown[]) => void;
        fbq?: (...args: unknown[]) => void;
    }
}

const metaNames: Record<string, string> = {
    page_view: "PageView",
    view_item: "ViewContent",
    add_to_cart: "AddToCart",
    add_to_wishlist: "AddToWishlist",
    begin_checkout: "InitiateCheckout",
    add_payment_info: "AddPaymentInfo",
    purchase: "Purchase",
    generate_lead: "Lead",
    sign_up: "CompleteRegistration",
    view_search_results: "Search",
    search: "Search",
    contact: "Contact",
    subscribe: "Subscribe",
};

const setup = (): Setup | undefined => (typeof window === "undefined" ? undefined : window.cmsAnalytics);

/** The page the visitor came to; in memory only, until they agree to marketing. */
let arrival = typeof window === "undefined" ? undefined : { url: window.location.href, referrer: document.referrer };

const randomId = (): string =>
    typeof crypto !== "undefined" && "randomUUID" in crypto ? crypto.randomUUID() : String(Date.now()) + Math.random().toString(16).slice(2);

/**
 * Sends one event the GA4 way (generate_lead, add_to_cart with items…):
 * in GTM mode to the dataLayer, else to gtag.js and the Pixel. eventId is the
 * id the server used for the same event, so Meta counts it once; server lists
 * where the server already sent it (GA4 never gets it twice).
 */
export function track(name: string, params: Params = {}, options: { eventId?: string; server?: string[] } = {}): void {
    const a = setup();
    if (!a || a.skip.includes(name)) {
        return;
    }
    const eventId = options.eventId ?? randomId();
    const server = options.server ?? [];
    if (a.mode === "gtm") {
        window.dataLayer = window.dataLayer ?? [];
        const base = { event: name, event_id: eventId, cms_server: server.join(",") };
        if ("items" in params) {
            // GTM's ecommerce convention: clear the previous object first.
            window.dataLayer.push({ ecommerce: null });
            window.dataLayer.push({ ...base, ecommerce: params });
        } else {
            // base last: a param named event would stop the tag's trigger.
            window.dataLayer.push({ ...params, ...base });
        }

        return;
    }
    if (a.ga4 && window.gtag && !server.includes("ga4")) {
        window.gtag("event", name, { ...params, event_id: eventId });
    }
    if (a.pixel && window.fbq) {
        const meta = metaNames[name];
        const data = metaData(params);
        if (meta) {
            window.fbq("track", meta, data, { eventID: eventId });
        } else {
            window.fbq("trackCustom", name, data, { eventID: eventId });
        }
    }
}

/** Meta's custom_data for GA4 params: items → contents and content_ids. */
function metaData(params: Params): Params {
    const out: Params = {};
    for (const [key, value] of Object.entries(params)) {
        if (key === "transaction_id") {
            out.order_id = value;
        } else if (key === "items" && Array.isArray(value)) {
            out.content_ids = value.map((item) => item.item_id);
            out.contents = value.map((item) => ({ id: item.item_id, quantity: item.quantity, item_price: item.price }));
            out.content_type = "product";
            out.num_items = value.reduce((n, item) => n + Number(item.quantity ?? 0), 0);
        } else {
            out[key] = value;
        }
    }

    return out;
}

/**
 * The search results page: view_search_results with the term and, when the
 * site knows it, how many results it found (results: 0 is a search that
 * found nothing; register results as a custom metric in GA4 to filter on it).
 */
export function trackSearch(term: string, results?: number): void {
    track("view_search_results", results === undefined ? { search_term: term } : { search_term: term, results });
}

/**
 * Starts measuring: a page_view on every Inertia visit after the first (the
 * tags send the first one), and the events the server flashed. Returns the
 * stop function.
 *
 * The flashed events come from Inertia's flash event, not navigate: a form
 * that posts back to its own URL ends in a replace visit, which fires no
 * navigate. Inertia fires flash again with the same data when the site adds
 * its own flash (router.flash), so each event_id is sent once.
 */
export function initAnalytics(router: RouterLike, options: { fileDownloads?: boolean } = {}): () => void {
    let first = true;
    const offNavigate = router.on("navigate", (event) => {
        if (!first) {
            pageView(event.detail.page.url);
        }
        first = false;
    });
    const sent = new Set<string>();
    const offFlash = router.on("flash", (event) => {
        const flashed = event.detail.flash?.cmsAnalytics;
        if (!Array.isArray(flashed)) {
            return;
        }
        for (const e of flashed as ServerEvent[]) {
            if (sent.has(e.event_id)) {
                continue;
            }
            sent.add(e.event_id);
            track(e.event, e.params ?? {}, { eventId: e.event_id, server: e.server });
        }
    });
    const stopDownloads = options.fileDownloads === false ? () => {} : trackFileDownloads();

    return () => {
        offNavigate();
        offFlash();
        stopDownloads();
    };
}

function pageView(url: string): void {
    const a = setup();
    if (!a) {
        return;
    }
    const location = new URL(url, window.location.origin).href;
    if (a.mode === "gtm") {
        window.dataLayer?.push({ event: "page_view", page_location: location, page_title: document.title });

        return;
    }
    if (a.ga4 && window.gtag) {
        window.gtag("event", "page_view", { page_location: location, page_title: document.title });
    }
    if (a.pixel && window.fbq) {
        window.fbq("track", "PageView");
    }
}

const downloadExtensions = /\.(pdf|docx?|xlsx?|pptx?|csv|txt|rtf|zip|rar|7z|gz|mp3|mp4|mov|avi|webm)$/i;

/**
 * file_download for clicks on links to files. Only in GTM mode: in the direct
 * mode GA4's enhanced measurement sends it already.
 */
export function trackFileDownloads(): () => void {
    if (typeof document === "undefined" || setup()?.mode !== "gtm") {
        return () => {};
    }
    const onClick = (event: MouseEvent) => {
        const link = (event.target as Element | null)?.closest?.("a[href]") as HTMLAnchorElement | null;
        if (!link) {
            return;
        }
        const url = new URL(link.href, window.location.href);
        if (!downloadExtensions.test(url.pathname)) {
            return;
        }
        const name = url.pathname.split("/").pop() ?? "";
        track("file_download", {
            file_name: name,
            file_extension: name.split(".").pop()?.toLowerCase(),
            link_url: url.href,
            link_text: link.textContent?.trim() ?? "",
        });
    };
    document.addEventListener("click", onClick, true);

    return () => document.removeEventListener("click", onClick, true);
}

/** The visitor's consent and the editor's banner texts. */
export const consent = {
    /** Whether the site asks for consent at all (Settings → Analytics). */
    get required(): boolean {
        return setup()?.consent.required ?? false;
    },
    /** What the visitor chose; decided is false until they choose. */
    get state(): Setup["state"] {
        return setup()?.state ?? { decided: true, analytics: true, marketing: true };
    },
    /** The banner's texts in locale (title, text, accept, reject, policy_url). */
    texts(locale: string): Record<string, string> {
        return setup()?.texts?.[locale] ?? {};
    },
    /**
     * Stores the visitor's choice for a year and tells the tags: Consent Mode,
     * the Pixel, and a cms_consent_update event in the dataLayer. A category
     * taken back removes the tags' cookies on the site's domain (_ga, _ga_*
     * for analytics; _fbp, _fbc for marketing); the server removes its own
     * (cms_sources) on the next request.
     */
    update(choice: { analytics: boolean; marketing: boolean }): void {
        const a = setup();
        if (!a) {
            return;
        }
        const granted = [choice.analytics && "analytics", choice.marketing && "marketing"].filter(Boolean).join(".") || "none";
        const secure = window.location.protocol === "https:" ? "; Secure" : "";
        document.cookie = `${a.consent.cookie}=${granted}; Max-Age=31536000; Path=/; SameSite=Lax${secure}`;
        a.state = { decided: true, ...choice };
        const g = (on: boolean) => (on ? "granted" : "denied");
        window.gtag?.("consent", "update", {
            analytics_storage: g(choice.analytics),
            ad_storage: g(choice.marketing),
            ad_user_data: g(choice.marketing),
            ad_personalization: g(choice.marketing),
        });
        window.fbq?.("consent", choice.marketing ? "grant" : "revoke");
        window.dataLayer?.push({ event: "cms_consent_update", analytics: choice.analytics, marketing: choice.marketing });
        forgetTagCookies(choice);
        if (choice.marketing && arrival) {
            sendArrival(arrival);
            arrival = undefined;
        }
    },
};

/** Gives the cms the first page's address and referrer, for "Where they came from". */
function sendArrival(from: { url: string; referrer: string }): void {
    const token = document.cookie.match(/(?:^|; )XSRF-TOKEN=([^;]*)/)?.[1];
    void fetch("/_cms/sources", {
        method: "POST",
        keepalive: true,
        headers: { "Content-Type": "application/json", Accept: "application/json", ...(token && { "X-XSRF-TOKEN": decodeURIComponent(token) }) },
        body: JSON.stringify(from),
    }).catch(() => {});
}

/** Removes the cookies of the categories the visitor did not agree to. */
function forgetTagCookies(choice: { analytics: boolean; marketing: boolean }): void {
    const names = document.cookie.split("; ").map((c) => c.split("=")[0]);
    const doomed = names.filter(
        (n) => (!choice.analytics && (n === "_ga" || n.startsWith("_ga_"))) || (!choice.marketing && (n === "_fbp" || n === "_fbc")),
    );
    // The tags set them on the widest domain they may (.example.com), which
    // the page cannot read back: expire them on the host and every parent.
    const parts = window.location.hostname.split(".");
    const domains = [""].concat(parts.slice(0, -1).map((_, i) => `; Domain=.${parts.slice(i).join(".")}`));
    for (const name of doomed) {
        for (const domain of domains) {
            document.cookie = `${name}=; Max-Age=0; Path=/${domain}`;
        }
    }
}
