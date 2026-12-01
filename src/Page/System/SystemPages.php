<?php

declare(strict_types=1);

namespace Tbtop\Cms\Page\System;

use Illuminate\Support\Facades\DB;
use InvalidArgumentException;
use Tbtop\Cms\Cache\CmsCache;
use Tbtop\Cms\Language\Languages;
use Tbtop\Cms\Page\Enums\PageStatus;
use Tbtop\Cms\Page\Models\Page;
use Tbtop\Cms\Page\PageTypeRegistry;
use Tbtop\Cms\Page\PageUrl;
use Tbtop\Cms\Page\Support\PageSlugWriter;
use Tbtop\Cms\Page\Support\TypeTemplateContent;
use Tbtop\Cms\Page\System\BuiltIn\ClientError;
use Tbtop\Cms\Page\System\BuiltIn\ErrorPage;
use Tbtop\Cms\Page\System\BuiltIn\Home;
use Tbtop\Cms\Page\System\BuiltIn\ServerError;

/**
 * The declared system pages and the rows that back them. A declaration
 * without a row is "missing": cms:doctor reports it and sync() (run by
 * cms:install and cms:system-pages) creates it. A row is never deleted
 * here — a key a host stops declaring keeps its page, which stays locked.
 */
class SystemPages
{
    public const string HOME = 'home';

    private const string KEY_PATTERN = '/^[a-z][a-z0-9_]{0,63}$/';

    /** @var array<string, SystemPage>|null */
    private ?array $pages = null;

    public function __construct(
        private readonly PageTypeRegistry $types,
        private readonly CmsCache $cache,
        private readonly PageUrl $pageUrl,
        private readonly Languages $languages,
    ) {}

    /** @return array<string, SystemPage> */
    public function all(): array
    {
        return $this->pages ??= $this->boot();
    }

    public function has(string $key): bool
    {
        return isset($this->all()[$key]);
    }

    public function get(string $key): SystemPage
    {
        return $this->all()[$key] ?? throw new InvalidArgumentException("System page [{$key}] is not registered.");
    }

    /** The row behind $key, published or not; null before sync() created it. */
    public function find(string $key): ?Page
    {
        return Page::query()->where('system_key', $key)->first();
    }

    public function home(): ?Page
    {
        return $this->find(self::HOME);
    }

    /**
     * Root-relative URL of the live page behind $key in $locale (current by
     * default), or null when it is missing, not live or has no URL.
     */
    public function url(string $key, ?string $locale = null): ?string
    {
        return $this->urls($locale)[$key] ?? null;
    }

    /**
     * Every live system page that is served at a URL, keyed by its key —
     * the `cms.systemPages` prop. Cached under the content version: one
     * query per locale, not one per key per request.
     *
     * @return array<string, string>
     */
    public function urls(?string $locale = null): array
    {
        $locale ??= (string) app()->getLocale();

        return $this->cache->rememberLive('system-pages:' . $locale, function () use ($locale): array {
            $keys = array_keys(array_filter($this->all(), static fn (SystemPage $page): bool => $page->hasUrl()));

            $pages = Page::query()->whereIn('system_key', $keys)->live()->with('slugs')->get()->keyBy('system_key');

            $urls = [];
            foreach ($keys as $key) {
                $path = $pages->get($key)?->pathFor($locale);

                if ($path !== null) {
                    $urls[$key] = $this->pageUrl->build($path, $locale);
                }
            }

            return $urls;
        });
    }

    /** @return list<string> declared keys with no row (trashed rows count as present: restore, don't duplicate) */
    public function missing(): array
    {
        $present = Page::withTrashed()->whereNotNull('system_key')->pluck('system_key')->all();

        return array_values(array_diff(array_keys($this->all()), $present));
    }

    /**
     * Creates the page of every missing key, published, in the default
     * locale. Idempotent.
     *
     * @return list<string> the keys it created
     */
    public function sync(): array
    {
        $created = [];

        foreach ($this->missing() as $key) {
            $this->create($this->get($key));
            $created[] = $key;
        }

        return $created;
    }

    private function create(SystemPage $definition): void
    {
        $locale = $this->languages->defaultLocale() ?: (string) (config('app.fallback_locale') ?: 'en');
        $name = $definition->name();

        DB::transaction(function () use ($definition, $locale, $name): void {
            $page = new Page;
            $page->forceFill([
                'type' => $definition->type(),
                'is_system' => true,
                'system_key' => $definition->key(),
                'status' => PageStatus::Published,
                'name' => [$locale => $name],
                'title' => [$locale => $name],
                'is_indexable' => $definition->isIndexable(),
                'sort_order' => 0,
            ]);

            if ($definition instanceof ErrorPage) {
                $page->error_class = $definition->errorClass();
                $page->setTranslation('heading', $locale, $definition->heading());
            }

            $content = $definition->content();
            $page->content = $content === null ? app(TypeTemplateContent::class)->contentFor($page) : TypeTemplateContent::normalize($content);
            $page->save();

            $slug = $definition->slug();
            app(PageSlugWriter::class)->sync($page, $slug === null ? [] : [$locale => $slug]);
        });
    }

    /** @return array<string, SystemPage> */
    private function boot(): array
    {
        $pages = [];

        /** @var list<class-string> $custom */
        $custom = (array) config('tbtop-cms.pages.system', []);

        // Container-resolved, as the built-in page types: a host overrides one by binding a subclass.
        foreach ([Home::class, ClientError::class, ServerError::class, ...$custom] as $class) {
            if (! is_a($class, SystemPage::class, true)) {
                throw new InvalidArgumentException("System page [{$class}] must extend " . SystemPage::class . '.');
            }

            /** @var SystemPage $page */
            $page = app($class);
            $key = $page->key();

            if (preg_match(self::KEY_PATTERN, $key) !== 1) {
                throw new InvalidArgumentException("System page [{$class}] key \"{$key}\" must match [a-z][a-z0-9_]*, at most 64 characters.");
            }

            if (isset($pages[$key])) {
                throw new InvalidArgumentException("System page [{$key}] is already registered; bind a subclass to replace a built-in one.");
            }

            $pages[$key] = $page;
        }

        return $pages;
    }

    /**
     * Declared pages whose type is unregistered or needs a parent — sync()
     * would fail on them. Reported by cms:doctor rather than thrown at boot,
     * which runs on every request.
     *
     * @return list<string>
     */
    public function invalid(): array
    {
        $invalid = [];

        foreach ($this->all() as $key => $page) {
            $type = $page->type();

            if (! $this->types->has($type) || $this->types->get($type)->requiresParent()) {
                $invalid[] = "{$key} → {$type}";
            }
        }

        return $invalid;
    }
}
