// The head's guard for Config.Analytics.PrivateParams: neither Google's tags
// nor the Pixel is told a private value, on a full load and on later visits.
import { afterAll, expect, test } from "bun:test";

const guard = await Bun.file(new URL("../../../go/cms/analytics_private.js", import.meta.url)).text();
const own = { pushState: history.pushState, replaceState: history.replaceState, Image: globalThis.Image };
const told: unknown[][] = [];
const pixel: unknown[][] = [];
const images: URL[] = [];

afterAll(() => {
    history.pushState = own.pushState;
    history.replaceState = own.replaceState;
    globalThis.Image = own.Image;
    delete window.fbq;
    delete window.gtag;
});

test("the tags get addresses without the private values", () => {
    history.replaceState(null, "", "/booking?token=SECRET&lang=en");
    const setup = { private: ["token"], pixel: "123", state: { decided: true, analytics: true, marketing: true } } as never;
    window.cmsAnalytics = setup;
    window.dataLayer = [];
    window.gtag = function () {
        window.dataLayer?.push(arguments);
    };
    const hooks = setup as { heldPixel(args: IArguments): boolean; holdPixel(): void };
    window.fbq = function () {
        if (!hooks.heldPixel(arguments)) {
            pixel.push([...arguments]);
        }
    };
    globalThis.Image = class {
        set src(url: string) {
            images.push(new URL(url));
        }
    } as never;
    new Function(guard)();
    // As gtag.js does: its own push over the one it found.
    const found = window.dataLayer.push;
    window.dataLayer.push = (...items: unknown[]) => {
        told.push(items);

        return found.apply(window.dataLayer, items);
    };

    window.fbq("track", "Purchase", { value: 5 }, { eventID: "order-1" });
    history.pushState(null, "", "/thanks");
    window.dataLayer.push({
        event: "gtm.historyChange-v2",
        "gtm.oldUrl": "https://a.example/booking?token=SECRET&lang=en",
        "gtm.newUrl": "https://a.example/thanks#a?token=SECRET",
    });
    window.fbq("track", "PageView");

    const origin = window.location.origin;
    expect(images.map((u) => [u.searchParams.get("ev"), u.searchParams.get("dl"), u.searchParams.get("cd[value]"), u.searchParams.get("eid")])).toEqual([
        ["Purchase", `${origin}/booking?lang=en`, "5", "order-1"],
    ]);
    // Held while the address is private, on again after it.
    expect(pixel).toEqual([
        ["consent", "revoke"],
        ["consent", "grant"],
        ["track", "PageView"],
    ]);
    const set = window.dataLayer.map((item) => Object.values(item as object)).filter((item) => item[0] === "set");
    expect(set.at(-1)).toEqual(["set", { page_location: `${origin}/thanks`, page_referrer: `${origin}/booking?lang=en` }]);
    expect(told.length).toBeGreaterThan(0);
    expect(JSON.stringify([window.dataLayer, told])).not.toContain("SECRET");
});
