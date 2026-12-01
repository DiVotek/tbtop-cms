<?php

declare(strict_types=1);

namespace Tbtop\Cms\Layout;

use Illuminate\Support\Str;
use InvalidArgumentException;
use Tbtop\Cms\Layout\BuiltIn\DefaultShell;
use Tbtop\Cms\Page\Models\Page;
use Tbtop\Cms\Page\PageTypeRegistry;

/** The Shell and the declared layouts, and which one a page uses. */
class Layouts
{
    private const string KEY_PATTERN = '/^[a-z][a-z0-9_]{0,63}$/';

    /** @var array<string, Layout>|null shell first */
    private ?array $layouts = null;

    public function __construct(private readonly PageTypeRegistry $types) {}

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
     * The layout a page renders in besides the Shell: its subtype's
     * layout(), else its base type's; null for none. A key no Layout is
     * registered under is a config error, as an unknown class is.
     */
    public function forPage(Page $page): ?Layout
    {
        $key = null;
        foreach ($this->types->forPage($page) as $type) {
            $key = $type->layout() ?? $key;
        }

        if ($key === null) {
            return null;
        }

        if ($key === Shell::KEY) {
            throw new InvalidArgumentException("Page type [{$page->type}] layout() may not name the Shell: it wraps every page already.");
        }

        return $this->get($key);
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

    /** @return array<string, Layout> */
    private function boot(): array
    {
        $shell = config('tbtop-cms.layout.shell', DefaultShell::class);
        /** @var list<class-string> $classes */
        $classes = (array) config('tbtop-cms.layout.layouts', []);

        $layouts = [];
        foreach ([$shell, ...$classes] as $index => $class) {
            $isShell = $index === 0;
            $expected = $isShell ? Shell::class : Layout::class;

            if (! is_string($class) || ! is_a($class, $expected, true) || (! $isShell && is_a($class, Shell::class, true))) {
                $what = $isShell ? 'tbtop-cms.layout.shell' : 'A layout';

                throw new InvalidArgumentException("{$what} [" . (is_string($class) ? $class : get_debug_type($class)) . "] must extend {$expected}" . ($isShell ? '.' : ' and not Shell.'));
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
        }

        return $layouts;
    }
}
