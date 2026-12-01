<?php

declare(strict_types=1);

namespace Tbtop\Cms\Settings\Groups;

use Illuminate\Support\Facades\Log;
use InvalidArgumentException;
use Tbtop\Cms\Admin\Pages\Support\SettingsForm;
use Tbtop\Cms\Block\MediaUrlResolver;
use Tbtop\Cms\Block\ResolveContext;
use Tbtop\Cms\Block\Support\LocaleFlattener;
use Tbtop\Cms\Block\Support\TranslatablePaths;
use Tbtop\Cms\Cache\CmsCache;
use Tbtop\Cms\Language\Languages;
use Tbtop\Cms\Settings\Settings;
use Throwable;

class SettingsGroups
{
    private const string KEY_PATTERN = '/^[a-z][a-z0-9_]{0,63}$/';

    /** Prefixes the built-in settings pages already store under. */
    private const array RESERVED = ['site', 'seo', 'mail', 'notifications'];

    /** @var array<string, SettingsGroup>|null */
    private ?array $groups = null;

    /** @var array<string, true>|null */
    private ?array $secretKeys = null;

    public function __construct(
        private readonly CmsCache $cache,
        private readonly Languages $languages,
        private readonly MediaUrlResolver $media,
    ) {}

    /** @return array<string, SettingsGroup> by key, in menu order */
    public function all(): array
    {
        return $this->groups ??= $this->boot();
    }

    public function has(string $key): bool
    {
        return isset($this->all()[$key]);
    }

    public function get(string $key): SettingsGroup
    {
        return $this->all()[$key] ?? throw new InvalidArgumentException("Settings group [{$key}] is not registered.");
    }

    /** Whether a store key belongs to a group's secret field: Settings encrypts it and keeps it off the site. */
    public function isSecretKey(string $storeKey): bool
    {
        if ($this->secretKeys === null) {
            $this->secretKeys = [];
            foreach ($this->all() as $group) {
                foreach ($group->secretFields() as $field) {
                    $this->secretKeys[$group->storeKey($field)] = true;
                }
            }
        }

        return isset($this->secretKeys[$storeKey]);
    }

    /**
     * resolve() of every public group for the locale, by key — what the
     * site gets under `cms.settings`. A group that throws is logged and
     * left out, as a failing block is.
     *
     * @return array<string, array<string, mixed>>
     */
    public function forFrontend(?string $locale = null): array
    {
        $locale ??= (string) app()->getLocale();

        return $this->cache->remember('settings-groups:' . $locale, function () use ($locale): array {
            $out = [];
            foreach ($this->all() as $key => $group) {
                if (! $group->isPublic()) {
                    continue;
                }

                try {
                    $out[$key] = $this->resolve($group, $locale);
                } catch (Throwable $e) {
                    Log::warning('settings_group.resolve_failed', ['group' => $key, 'error' => $e->getMessage()]);
                }
            }

            return $out;
        });
    }

    /** @return array<string, mixed> */
    public function resolve(SettingsGroup $group, ?string $locale = null): array
    {
        $locale ??= (string) app()->getLocale();
        $fallback = $this->languages->defaultLocale();
        $locales = array_column($this->languages->all(), 'locale');
        $fields = array_values($group->fieldMap());

        $input = LocaleFlattener::flattenData($group->values(), $locale, $fallback, $locales, TranslatablePaths::of($fields));

        return $group->resolve($input, new ResolveContext($locale, $fallback, null, $this->media));
    }

    /**
     * Stores a submitted form: beforeSave(), then every field present in its
     * result, then saved(). A secret field submitted as null is cleared
     * (only a clearable() one can submit null).
     *
     * @param  array<string, mixed>  $form
     */
    public function save(SettingsGroup $group, array $form): void
    {
        $fields = $group->fieldMap();
        $input = $group->beforeSave(array_intersect_key($form, $fields));

        $map = [];
        foreach (array_keys(array_intersect_key($input, $fields)) as $field) {
            $map[$field] = $group->storeKey($field);
        }

        $apply = $input;
        foreach ($group->secretFields() as $field) {
            if (array_key_exists($field, $input) && $input[$field] === null) {
                $apply[SettingsForm::clearField($field)] = true;
            }
        }

        SettingsForm::apply($apply, $map, app(Settings::class));
        $group->saved($input);
    }

    /**
     * Stored values for the admin form; a never-saved field is absent so the
     * form shows its ->default(). Secrets are included decrypted: the form
     * only uses them to show "Set" and strips them before the page ships.
     *
     * @return array<string, mixed>
     */
    public function record(SettingsGroup $group): array
    {
        $settings = app(Settings::class);
        $missing = new \stdClass;
        $record = [];

        foreach (array_keys($group->fieldMap()) as $field) {
            $value = $settings->get($group->storeKey($field), $missing);
            if ($value !== $missing) {
                $record[$field] = $value;
            }
        }

        return $record;
    }

    /** @return array<string, SettingsGroup> */
    private function boot(): array
    {
        $groups = [];

        /** @var list<class-string> $classes */
        $classes = (array) config('tbtop-cms.settings.groups', []);

        foreach ($classes as $class) {
            if (! is_a($class, SettingsGroup::class, true)) {
                throw new InvalidArgumentException("Settings group [{$class}] must extend " . SettingsGroup::class . '.');
            }

            /** @var SettingsGroup $group */
            $group = app($class);
            $key = $group->key();

            if (preg_match(self::KEY_PATTERN, $key) !== 1) {
                throw new InvalidArgumentException("Settings group [{$class}] key \"{$key}\" must match [a-z][a-z0-9_]*, at most 64 characters.");
            }

            if (in_array($key, self::RESERVED, true)) {
                throw new InvalidArgumentException("Settings group key \"{$key}\" is used by the built-in settings.");
            }

            if (isset($groups[$key])) {
                throw new InvalidArgumentException("Settings group [{$key}] is already registered.");
            }

            $groups[$key] = $group;
        }

        uasort($groups, static fn (SettingsGroup $a, SettingsGroup $b): int => $a->order() <=> $b->order());

        return $groups;
    }
}
