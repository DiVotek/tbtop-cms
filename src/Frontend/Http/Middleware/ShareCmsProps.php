<?php

declare(strict_types=1);

namespace Tbtop\Cms\Frontend\Http\Middleware;

use Closure;
use Illuminate\Http\Request;
use Illuminate\Support\ViewErrorBag;
use Inertia\Inertia;
use Symfony\Component\HttpFoundation\Response;
use Tbtop\Cms\Frontend\Support\CurrentPage;
use Tbtop\Cms\Language\Languages;
use Tbtop\Cms\Layout\LayoutResolver;
use Tbtop\Cms\Layout\Layouts;
use Tbtop\Cms\Page\Models\Page;
use Tbtop\Cms\Page\System\SystemPages;
use Tbtop\Cms\Settings\Groups\SettingsGroups;
use Tbtop\Cms\Settings\Settings;
use Tbtop\Cms\Settings\SiteContacts;

class ShareCmsProps
{
    public function __construct(
        private readonly Languages $languages,
        private readonly Settings $settings,
        private readonly LayoutResolver $layoutResolver,
        private readonly Layouts $layouts,
        private readonly CurrentPage $currentPage,
        private readonly SystemPages $systemPages,
        private readonly SettingsGroups $settingsGroups,
    ) {}

    public function handle(Request $request, Closure $next): Response
    {
        $rootView = config('tbtop-cms.render.root_view');

        if (is_string($rootView) && $rootView !== '') {
            Inertia::setRootView($rootView);
        }

        Inertia::share('cms', fn (): array => [
            'settings' => [...$this->settings->forFrontend(), ...$this->contacts(), ...$this->settingsGroups->forFrontend()],
            'locale' => (string) app()->getLocale(),
            'defaultLocale' => $this->languages->defaultLocale(),
            'languages' => $this->frontendLanguages(),
            'shell' => $this->shell(),
            'layout' => $this->legacyLayout(),
            'systemPages' => $this->systemPages->urls(),
            // What CmsRenderer's showErrors is wired to: a developer console line, never anything on the page.
            'debug' => (bool) config('app.debug'),
            // Fixed UI text the stock CmsPage renders, translated for the request locale.
            'strings' => [
                'previewBanner' => __('tbtop-cms::pages.preview.banner'),
            ],
        ]);

        Inertia::share('errors', Inertia::always($this->validationErrors($request)));

        return $next($request);
    }

    /**
     * The contacts under the settings keys they were stored at before the
     * Phones, Emails and Socials collections took over, in the same row
     * shapes, so a template reading `cms.settings['site.contacts.phones']`
     * keeps working.
     *
     * @return array<string, list<array<string, string|null>>>
     */
    private function contacts(): array
    {
        $contacts = app(SiteContacts::class);

        return [
            SiteContacts::PHONES => array_map(static fn (string $number): array => ['number' => $number], $contacts->phones()),
            SiteContacts::EMAILS => array_map(static fn (string $address): array => ['address' => $address], $contacts->emails()),
            SiteContacts::SOCIALS => $contacts->socials(),
        ];
    }

    /** @return list<array{locale: string, name: string, is_default: bool}> */
    private function frontendLanguages(): array
    {
        return array_map(
            static fn (array $row): array => [
                'locale' => $row['locale'],
                'name' => $row['name'],
                'is_default' => $row['is_default'],
            ],
            $this->languages->frontendActive(),
        );
    }

    /** @return array{key: string, data: array<string, mixed>} */
    private function shell(): array
    {
        return $this->layoutResolver->forSite($this->layouts->shell(), $this->formPage());
    }

    /**
     * `cms.layout` from before layouts were declared: the Shell's blocks
     * fields as block lists (`header`, `footer` on the default Shell).
     *
     * @return array<string, mixed>
     */
    private function legacyLayout(): array
    {
        return $this->layoutResolver->blocks($this->layouts->shell(), $this->formPage());
    }

    /**
     * The page layout form blocks post to: the current page, else the home
     * page (blocks.md#layout-blocks); neither leaves them unbound rather
     * than pointing at a made-up page.
     */
    private function formPage(): ?Page
    {
        return $this->currentPage->get() ?? $this->systemPages->home();
    }

    private function validationErrors(Request $request): object
    {
        if (! $request->hasSession()) {
            return (object) [];
        }

        $bag = $request->session()->get('errors');

        if (! $bag instanceof ViewErrorBag) {
            return (object) [];
        }

        return (object) array_map(
            static fn (array $messages): string => $messages[0],
            $bag->getBag('default')->getMessages(),
        );
    }
}
