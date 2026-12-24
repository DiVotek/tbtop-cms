// The site client's public API: what the npm package @tbtop/cms-client exports
// (packages/cms-client). The admin parts (./admin) are not in it: the Go module
// embeds them as a plugin, a PHP host imports them from vendor.

export { CmsHead, type Seo, type SeoAlternate } from "./CmsHead";
export { CmsImage, type MediaImage } from "./CmsImage";
export { type ContactSettings, type Contacts, contactsOf, telOf } from "./contacts";
export { CmsBlocks, type CmsLayouts, type LayoutComponent, type LayoutPageProps, type LayoutProp, useCmsRender, withCmsLayouts } from "./CmsLayout";
export { default as CmsPage, CmsPageContent, type CmsPageProps, DefaultShell } from "./CmsPage";
export { CmsRenderer } from "./CmsRenderer";
export { type CatalogLike, type DroppedBlock, dropBrokenBlocks, hasElements, type RenderSpec } from "./blockErrors";

// The stock blocks the cms registers (Hero, ContactForm) and the default
// catalog/registry <CmsPage> draws with: Fragment plus those two. A host with
// blocks of its own passes its generated catalog and registry to
// withCmsLayouts(), and its blocks/Hero.tsx can re-export Hero from here.
export { type ContactFormProps, contactFormProps, type HeroProps, heroProps } from "./blocks.generated";
export { ContactForm } from "./blocks/ContactForm";
export { Hero } from "./blocks/Hero";
export { SiteCode, type SiteCodeProps, installSiteSSR, registerSiteModule, siteCodeReady } from "./SiteCode";
export { catalog } from "./catalog";
export { registry } from "./registry";
