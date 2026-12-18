import { CmsBlocks, type LayoutComponent } from "@cms/CmsLayout";

/** The promo layout: its tagline and banner blocks above the page. */
export const Promo: LayoutComponent = ({ data, children }) => (
    <>
        {typeof data.tagline === "string" && data.tagline !== "" ? (
            <p className="bg-neutral-900 px-6 py-2 text-center text-sm text-white">{data.tagline}</p>
        ) : null}
        <CmsBlocks spec={data.banner} />
        <main>{children}</main>
    </>
);
