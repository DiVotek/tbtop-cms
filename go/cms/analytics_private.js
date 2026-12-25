(function (a) {
    var names = a.private.map(function (n) { return n.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"); }).join("|");
    var find = new RegExp("([?&])(?:" + names + ")=[^&#]*", "g");
    var clean = function (s) {
        var cut = s.replace(find, "$1");
        return cut === s ? s : cut.replace(/([?&])&+/g, "$1").replace(/[?&](?=#|$)/, "");
    };
    var scrub = function (v, depth) {
        for (var k in v) {
            if (typeof v[k] === "string") {
                v[k] = clean(v[k]);
            } else if (depth && v[k] && (v[k].constructor === Object || Array.isArray(v[k]))) {
                scrub(v[k], depth - 1);
            }
        }
    };
    // Google's scripts replace dataLayer.push with their own and tell it of
    // history changes with the whole address: whoever takes push gets it
    // behind the cut.
    var push = window.dataLayer.push;
    Object.defineProperty(window.dataLayer, "push", {
        configurable: true,
        get: function () {
            var inner = push;
            return function () {
                for (var i = 0; i < arguments.length; i++) {
                    scrub(arguments[i], 3);
                }
                return inner.apply(window.dataLayer, arguments);
            };
        },
        set: function (fn) { push = fn; },
    });
    // The Pixel takes no address but the browser's. While that one (or the
    // referrer) holds a private value it is held by its consent switch, and the
    // site's own events go to Meta's image address with the cut one.
    var from = document.referrer;
    var at = location.href;
    var held = false;
    var hold = function () {
        var dirty = clean(at) !== at || clean(document.referrer) !== document.referrer;
        if (dirty === held) {
            return;
        }
        // Without marketing consent it is off already, and two revokes take
        // two grants.
        if (dirty && a.state.marketing) {
            window.fbq("consent", "revoke");
        }
        held = dirty;
        if (!dirty && a.state.marketing) {
            window.fbq("consent", "grant");
        }
    };
    var cookie = function (name) {
        var m = document.cookie.match(new RegExp("(?:^|; )" + name + "=([^;]*)"));
        return m ? m[1] : "";
    };
    a.heldPixel = function (args) {
        if (!held) {
            return false;
        }
        if (args[0] === "consent") {
            // The visitor's choice: hold reads it on the next page.
            return true;
        }
        if (!a.state.marketing || (args[0] !== "track" && args[0] !== "trackCustom")) {
            return false;
        }
        var q = new URLSearchParams({ id: a.pixel, ev: args[1], dl: clean(at), rl: clean(from), if: "false", ts: String(Date.now()) });
        for (var k in args[2]) {
            var v = args[2][k];
            q.set("cd[" + k + "]", typeof v === "object" ? JSON.stringify(v) : String(v));
        }
        [["eid", args[3] && args[3].eventID], ["fbp", cookie("_fbp")], ["fbc", cookie("_fbc")]].forEach(function (p) {
            if (p[1]) {
                q.set(p[0], p[1]);
            }
        });
        new Image().src = "https://www.facebook.com/tr/?" + q;
        return true;
    };
    a.holdPixel = hold;
    var tell = function () {
        window.gtag("set", { page_location: at, page_referrer: from });
        if (window.fbq) {
            hold();
        }
    };
    var moved = function () {
        if (location.href !== at) {
            from = at;
            at = location.href;
            tell();
        }
    };
    ["pushState", "replaceState"].forEach(function (name) {
        var own = history[name];
        history[name] = function () {
            var out = own.apply(history, arguments);
            moved();
            return out;
        };
    });
    window.addEventListener("popstate", moved);
    tell();
})(window.cmsAnalytics);
