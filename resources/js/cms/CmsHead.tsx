import { Head, usePage } from "@inertiajs/react";
import type { DetailedHTMLProps, LinkHTMLAttributes } from "react";

// Inertia's <Head> renders children through its own string builder (Head.ts,
// renderTagStart), keyed off the literal JSX prop names — not through React's
// DOM renderer, which is the only reason this repo can otherwise rely on
// React's stricter `hrefLang` JSX typing. The output HTML attribute must be
// the literal lowercase `hreflang` to byte-match head.blade.php (both feed
// the same Inertia head-manager dedup/DOM-diff), so this alias widens just
// that one attribute to accept it.
type AlternateLinkProps = Omit<DetailedHTMLProps<LinkHTMLAttributes<HTMLLinkElement>, HTMLLinkElement>, "hrefLang"> & {
    hreflang: string;
    "head-key": string;
};
const AlternateLink = "link" as unknown as (props: AlternateLinkProps) => null;

export interface SeoAlternate {
    locale: string;
    url: string;
}

export interface Seo {
    title: string;
    description: string;
    canonical: string | null;
    ogImage: string | null;
    ogImageAlt: string | null;
    ogImageType: string | null;
    ogImageWidth: number | null;
    ogImageHeight: number | null;
    ogTitle: string;
    ogDescription: string;
    noindex: boolean;
    siteName: string;
    ogType: string;
    ogUrl: string | null;
    ogLocale: string | null;
    ogLocaleAlternates: string[];
    articlePublishedTime: string | null;
    articleModifiedTime: string | null;
    articleAuthor: string | null;
    twitterCard: string;
    /** The page in every language it has, its own included: for a language switcher too. */
    alternates: SeoAlternate[];
    /**
     * Page 2 and on of a paged archive: `alternates` still lead to the first
     * page in each language, but are no hreflang of this one.
     */
    paged?: boolean;
    xDefault: string | null;
    favicon: string | null;
    verificationGoogle: string | null;
    verificationBing: string | null;
    jsonLd: Record<string, unknown>[];
}

/**
 * The page's <head> from its seo prop. A server that renders the head itself
 * and ships it as the Inertia `head` prop (Laravel for Go) owns it: CmsHead
 * steps aside, and the app turns on `serverHead: true` in createInertiaApp so
 * client visits keep it current. Two heads with different keys would both land
 * in the SSR HTML.
 */
export function CmsHead({ seo }: { seo: Seo }) {
    if (Array.isArray(usePage().props.head)) {
        return null;
    }
    const showAlternates = seo.alternates.length > 1 && !seo.paged;

    return (
        <Head title={seo.title}>
            {seo.description ? <meta head-key="meta-description" name="description" content={seo.description} /> : null}
            {seo.canonical ? <link head-key="link-canonical" rel="canonical" href={seo.canonical} /> : null}
            {seo.noindex ? <meta head-key="meta-robots" name="robots" content="noindex" /> : null}
            {seo.favicon ? <link head-key="link-icon" rel="icon" href={seo.favicon} /> : null}
            {seo.verificationGoogle ? (
                <meta head-key="verification-google" name="google-site-verification" content={seo.verificationGoogle} />
            ) : null}
            {seo.verificationBing ? <meta head-key="verification-bing" name="msvalidate.01" content={seo.verificationBing} /> : null}
            {/* GTM is not rendered here: the InjectGtm middleware inserts Google's
                snippet into the full-page HTML outside Inertia's head manager, so it
                survives hydration and SPA navigations without being re-inserted. */}
            {showAlternates
                ? seo.alternates.map((alternate) => (
                      <AlternateLink
                          key={alternate.locale}
                          head-key={`alternate-${alternate.locale}`}
                          rel="alternate"
                          hreflang={alternate.locale}
                          href={alternate.url}
                      />
                  ))
                : null}
            {showAlternates && seo.xDefault ? (
                <AlternateLink head-key="alternate-x-default" rel="alternate" hreflang="x-default" href={seo.xDefault} />
            ) : null}
            <meta head-key="og-type" property="og:type" content={seo.ogType} />
            {seo.ogUrl ? <meta head-key="og-url" property="og:url" content={seo.ogUrl} /> : null}
            {seo.siteName ? <meta head-key="og-site-name" property="og:site_name" content={seo.siteName} /> : null}
            {seo.ogLocale ? <meta head-key="og-locale" property="og:locale" content={seo.ogLocale} /> : null}
            {seo.ogLocaleAlternates.map((locale) => (
                <meta key={locale} head-key={`og-locale-alternate-${locale}`} property="og:locale:alternate" content={locale} />
            ))}
            {seo.ogTitle ? <meta head-key="og-title" property="og:title" content={seo.ogTitle} /> : null}
            {seo.ogDescription ? <meta head-key="og-description" property="og:description" content={seo.ogDescription} /> : null}
            {/* Children of <Head> must stay flat elements: Inertia's head manager renders
                each child itself and does not unwrap fragments — a <>…</> group comes out
                of SSR as a literal "<Symbol(react.fragment)>" tag and loses its head-keys. */}
            {seo.ogImage ? <meta head-key="og-image" property="og:image" content={seo.ogImage} /> : null}
            {seo.ogImage && seo.ogImageAlt ? (
                <meta head-key="og-image-alt" property="og:image:alt" content={seo.ogImageAlt} />
            ) : null}
            {seo.ogImage && seo.ogImageType ? (
                <meta head-key="og-image-type" property="og:image:type" content={seo.ogImageType} />
            ) : null}
            {seo.ogImage && seo.ogImageWidth && seo.ogImageHeight ? (
                <meta head-key="og-image-width" property="og:image:width" content={String(seo.ogImageWidth)} />
            ) : null}
            {seo.ogImage && seo.ogImageWidth && seo.ogImageHeight ? (
                <meta head-key="og-image-height" property="og:image:height" content={String(seo.ogImageHeight)} />
            ) : null}
            {seo.ogType === "article" && seo.articlePublishedTime ? (
                <meta head-key="article-published-time" property="article:published_time" content={seo.articlePublishedTime} />
            ) : null}
            {seo.ogType === "article" && seo.articleModifiedTime ? (
                <meta head-key="article-modified-time" property="article:modified_time" content={seo.articleModifiedTime} />
            ) : null}
            {seo.ogType === "article" && seo.articleAuthor ? (
                <meta head-key="article-author" property="article:author" content={seo.articleAuthor} />
            ) : null}
            <meta head-key="twitter-card" name="twitter:card" content={seo.twitterCard} />
            {seo.ogTitle ? <meta head-key="twitter-title" name="twitter:title" content={seo.ogTitle} /> : null}
            {seo.ogDescription ? (
                <meta head-key="twitter-description" name="twitter:description" content={seo.ogDescription} />
            ) : null}
            {seo.ogImage ? <meta head-key="twitter-image" name="twitter:image" content={seo.ogImage} /> : null}
            {seo.ogImage && seo.ogImageAlt ? (
                <meta head-key="twitter-image-alt" name="twitter:image:alt" content={seo.ogImageAlt} />
            ) : null}
            {seo.jsonLd.map((object, index) => (
                // index is the stable identity here (see head.blade.php's matching comment), not a list-reorder key.
                <script key={index} head-key={`jsonld-${index}`} type="application/ld+json">
                    {/* Must not let a page title/label containing "</script>" break out of the
                        script tag — json_encode(JSON_HEX_TAG) is the server-side equivalent of
                        this same defense, see head.blade.php. */}
                    {JSON.stringify(object).replace(/</g, "\\u003c")}
                </script>
            ))}
        </Head>
    );
}
