import { withCmsLayouts } from "@cms/CmsLayout";
import { CmsPageContent, DefaultShell } from "@cms/CmsPage";
import { catalog } from "../../catalog";
import { Promo } from "../../layouts/Promo";
import { registry } from "../../registry";

export default withCmsLayouts(CmsPageContent, { shell: DefaultShell, layouts: { promo: Promo }, catalog, registry });
