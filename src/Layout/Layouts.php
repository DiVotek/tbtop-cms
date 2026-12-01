<?php

declare(strict_types=1);

namespace Tbtop\Cms\Layout;

use Illuminate\Support\Str;
use InvalidArgumentException;
use Tbtop\Cms\Layout\BuiltIn\DefaultShell;
use Tbtop\Cms\Page\Models\Page;
use Tbtop\Cms\Page\PageTypeRegistry;
use Tbtop\Cms\Page\System\SystemPages;

/** The Shell and the declared layouts, and which one a page uses. */
class Layouts
{
    private const string KEY_PATTERN = '/^[a-z][a-z0-9_]{0,63}$/';

    /** @var array<string, Layout>|null shell first */
    private ?array $layouts = null;

    /** @var array<class-string, Layout> */
    private array $byClass = [];

    public function __construct(
        private readonly PageTypeRegistry $types,
        private readonly SystemPages $systemPages,
    ) {}

    /** @return array<string, Layout> by key, the Shell first */
    public function all(): array
    {
        return $this->layouts ??= $this->boot();
    }

    public function shell(): Layout
    {
        return $this->all()[Shell::KEY];
    }

    public function has(string $key): bool
    {
        return isset($this->all()[$key]);
    }

    public function get(string $key): Layout
    {
        return $this->all()[$key] ?? throw new InvalidArgumentException("Layout [{$key}] is not registered.");
    }

    /**
     * The layout a page renders in besides the Shell: its system page's
     * $layout, else its subtype's, else its base type's; null for none.
     */
    public function forPage(Page $page): ?Layout
    {
        $class = $this->systemPageLayout($page);
        if ($class === null) {
            foreach ($this->types->forPage($page) as $type) {
                $class = $type->layout() ?? $class;
            }
        }

        if ($class === null) {
            return null;
        }

        $this->all();

        return $this->byClass[$class] ?? throw new InvalidArgumentException("Layout [{$class}] is not registered.");
    }

    /**
     * Labels of the page types and system pages that name $layout; empty for
     * the Shell, which wraps every page, and for a layout nothing names.
     *
     * @return list<string>
     */
    public function usedBy(Layout $layout): array
    {
        $class = $layout::class;
        $labels = [];
        foreach ($this->types->all() as $type) {
            if ($type->layout() === $class) {
                $labels[] = $type->label();
            }
        }
        foreach ($this->systemPages->all() as $page) {
            if ($page->layout() === $class) {
                $labels[] = $page->name();
            }
        }

        return $labels;
    }

    /**
     * Every blocks field's area address → [layout, field].
     *
     * @return array<string, array{0: Layout, 1: string}>
     */
    public function areas(): array
    {
        $areas = [];
        foreach ($this->all() as $layout) {
            foreach (array_keys($layout->blockFields()) as $field) {
                $areas[$layout->area($field)] = [$layout, $field];
            }
        }

        return $areas;
    }

    /** The blocks field's label ("Header"), "Shell · Header" with the layout; the address itself when not declared. */
    public function areaLabel(string $area, bool $withLayout = false): string
    {
        $found = $this->areas()[$area] ?? null;
        if ($found === null) {
            return $area;
        }

        [$layout, $field] = $found;

        $label = $layout->blockFields()[$field]->labelText() ?? Str::headline($field);

        return $withLayout ? $layout->label() . ' · ' . $label : $label;
    }

    /** @return class-string|null */
    private function systemPageLayout(Page $page): ?string
    {
        $key = $page->system_key;

        return is_string($key) && $this->systemPages->has($key) ? $this->systemPages->get($key)->layout() : null;
    }

    /**
     * The configured Shell and layouts, then every Layout a page type or a
     * system page names: naming one registers it, the config only lists
     * those nothing names yet.
     *
     * @return array<string, Layout>
     */
    private function boot(): array
    {
        $named = [];
        foreach ($this->types->all() as $type) {
            $named[] = [$type->layout(), 'Page type [' . $type->key() . '] $layout'];
        }
        foreach ($this->systemPages->all() as $page) {
            $named[] = [$page->layout(), 'System page [' . $page->key() . '] $layout'];
        }

        $sources = [[config('tbtop-cms.layout.shell', DefaultShell::class), 'tbtop-cms.layout.shell']];
        foreach ((array) config('tbtop-cms.layout.layouts', []) as $class) {
            $sources[] = [$class, 'A layout'];
        }
        foreach ($named as [$class, $source]) {
            if ($class !== null) {
                $sources[] = [$class, $source];
            }
        }

        $layouts = [];
        $this->byClass = [];
        foreach ($sources as $index => [$class, $source]) {
            $isShell = $index === 0;
            $expected = $isShell ? Shell::class : Layout::class;
            if (! is_string($class) || ! is_a($class, $expected, true) || (! $isShell && is_a($class, Shell::class, true))) {
                throw new InvalidArgumentException("{$source} [" . (is_string($class) ? $class : get_debug_type($class)) . "] must extend {$expected}" . ($isShell ? '.' : ' and not Shell: the Shell wraps every page already.'));
            }

            // Several types may name one layout.
            if (isset($this->byClass[$class])) {
                continue;
            }

            /** @var Layout $layout */
            $layout = app($class);
            $key = $layout->key();

            if (preg_match(self::KEY_PATTERN, $key) !== 1) {
                throw new InvalidArgumentException("Layout [{$class}] key \"{$key}\" must match [a-z][a-z0-9_]*, at most 64 characters.");
            }

            if (isset($layouts[$key])) {
                throw new InvalidArgumentException("Layout [{$key}] is already registered.");
            }

            $layouts[$key] = $layout;
            $this->byClass[$class] = $layout;
        }

        return $layouts;
    }
}
