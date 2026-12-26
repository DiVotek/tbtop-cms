import { withCmsLayouts } from "@cms/CmsLayout";
import { CmsPageContent, DefaultShell } from "@cms/CmsPage";
import type { ComponentProps } from "react";
import { catalog } from "../../catalog";
import { AnnouncementBar } from "../../components/Announcement";
import { Promo } from "../../layouts/Promo";
import { registry } from "../../registry";

function Content(props: ComponentProps<typeof CmsPageContent>) {
	return (
		<>
			<AnnouncementBar />
			<CmsPageContent {...props} />
		</>
	);
}

export default withCmsLayouts(Content, { shell: DefaultShell, layouts: { promo: Promo }, catalog, registry });
