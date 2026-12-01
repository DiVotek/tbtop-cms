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
 * Declared system pages and their rows; sync() creates the missing ones.
 * Never deletes: an undeclared key keeps its page, still locked.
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

    /** Root-relative URL of the live page behind $key; null when missing, not live or URL-less. */
    public function url(string $key, ?string $locale = null): ?string
    {
        return $this->urls($locale)[$key] ?? null;
    }

    /**
     * `cms.systemPages`: URL of every live system page that has one, by key.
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

    /**
     * Declared pages sync() would fail on: type unregistered or needing a
     * parent. cms:doctor reports them; boot does not throw on every request.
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

        // Container-resolved, as the built-in page types: a host may also bind a subclass.
        foreach ($this->classes() as $class) {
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
                throw new InvalidArgumentException("System page [{$key}] is already registered; to replace a built-in one, extend its class.");
            }

            $pages[$key] = $page;
        }

        return $pages;
    }

    /**
     * The built-ins, each replaced in place by a configured class that
     * extends it (a published stub), then the host's own pages.
     *
     * @return list<mixed>
     */
    private function classes(): array
    {
        $builtIn = [Home::class => Home::class, ClientError::class => ClientError::class, ServerError::class => ServerError::class];
        $own = [];

        foreach ((array) config('tbtop-cms.pages.system', []) as $class) {
            $base = is_string($class) ? array_find(array_keys($builtIn), static fn (string $b): bool => is_a($class, $b, true)) : null;
            if ($base === null) {
                $own[] = $class;

                continue;
            }

            if ($builtIn[$base] !== $base) {
                throw new InvalidArgumentException("System page [{$class}] replaces [{$base}], already replaced by [{$builtIn[$base]}].");
            }

            $builtIn[$base] = $class;
        }

        return [...array_values($builtIn), ...$own];
    }
}
