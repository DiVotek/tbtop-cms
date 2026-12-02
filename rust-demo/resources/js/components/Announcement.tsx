import { usePage } from "@inertiajs/react";

type Link = { href: string; label: string } | null;
type Announcement = { enabled: boolean; text: string | null; link: Link };

/** The bar of the `announcement` settings group (`cms.settings.announcement`). */
export function AnnouncementBar() {
	const { cms } = usePage<{ cms: { settings: { announcement?: Announcement } } }>().props;
	const bar = cms.settings.announcement;
	if (!bar?.enabled || !bar.text) {
		return null;
	}
	return (
		<div className="bg-neutral-900 px-4 py-2 text-center text-sm text-white">
			{bar.text}
			{bar.link && (
				<a className="ml-2 underline" href={bar.link.href}>
					{bar.link.label}
				</a>
			)}
		</div>
	);
}
