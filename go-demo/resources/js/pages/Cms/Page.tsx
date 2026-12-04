import { CmsBlocks, type LayoutComponent, withCmsLayouts } from "@cms/CmsLayout";
import { CmsPageContent, DefaultShell } from "@cms/CmsPage";
import { usePage } from "@inertiajs/react";
import type { CmsProp, LayoutData } from "../../cms/cms.generated";

// The go-demo's site page: the cms page in the default Shell, with the
// contacts under it, and its promo layout. Every type comes from
// cms.generated.ts (`cms:blocks:types`): a renamed Go field breaks this build.

/** The shared cms prop, typed by the generated CmsProp. */
function useCms(): CmsProp {
    return usePage<{ cms: CmsProp }>().props.cms;
}

function Contacts() {
    const { settings } = useCms();
    const phones = settings["site.contacts.phones"];
    const emails = settings["site.contacts.emails"];
    const socials = settings["site.contacts.socials"];
    if (phones.length + emails.length + socials.length === 0) {
        return null;
    }

    return (
        <address>
            {phones.map((p) => (
                <a key={p.number} href={`tel:${p.number}`}>
                    {p.number}
                </a>
            ))}
            {emails.map((e) => (
                <a key={e.address} href={`mailto:${e.address}`}>
                    {e.address}
                </a>
            ))}
            {socials.map((s) => (
                <a key={s.href} href={s.href}>
                    {s.name ?? s.label}
                </a>
            ))}
        </address>
    );
}

const Shell: LayoutComponent<LayoutData["shell"]> = ({ data, children }) => (
    <DefaultShell data={data}>
        {children}
        <Contacts />
    </DefaultShell>
);

/** The promo layout: its tagline and banner blocks above the page. */
const Promo: LayoutComponent<LayoutData["promo"]> = ({ data, children }) => (
    <>
        {data.tagline ? <p>{data.tagline}</p> : null}
        <CmsBlocks spec={data.banner} />
        {children}
    </>
);

export default withCmsLayouts<object, LayoutData>(CmsPageContent, { shell: Shell, layouts: { promo: Promo } });
