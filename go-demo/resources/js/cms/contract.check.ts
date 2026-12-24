// The keys @tbtop/cms-client reads from the cms prop must be in the cms prop
// the Go cms sends (CmsProp, generated): a key renamed in Go fails
// `bun run typecheck` here instead of drawing nothing on a live site.
import type { CmsPageProps, ContactSettings, LayoutPageProps } from "@tbtop/cms-client";
import type { CmsProp, CmsSettings } from "./cms.generated";

type DeepRequired<T> = T extends readonly (infer U)[] ? DeepRequired<U>[] : T extends object ? { [K in keyof T]-?: DeepRequired<T[K]> } : T;
type Fits<Sent, Read> = [Sent] extends [Read] ? true : never;

export const cmsPageReads: Fits<CmsProp, DeepRequired<NonNullable<CmsPageProps["cms"]>>> = true;
export const cmsLayoutReads: Fits<CmsProp, DeepRequired<NonNullable<LayoutPageProps["cms"]>>> = true;
export const contactsRead: Fits<CmsSettings, ContactSettings> = true;
