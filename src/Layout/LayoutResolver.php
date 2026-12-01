<?php

declare(strict_types=1);

namespace Tbtop\Cms\Layout;

use Illuminate\Support\Facades\Schema;
use Tbtop\Cms\Block\MediaUrlResolver;
use Tbtop\Cms\Block\ResolveContext;
use Tbtop\Cms\Block\ResolvedBlock;
use Tbtop\Cms\Block\Support\LocaleFlattener;
use Tbtop\Cms\Block\Support\TranslatablePaths;
use Tbtop\Cms\Cache\CmsCache;
use Tbtop\Cms\Frontend\Form\FormActionBinder;
use Tbtop\Cms\Frontend\Render\PageSpecAssembler;
use Tbtop\Cms\Language\Languages;
use Tbtop\Cms\Layout\Models\Layout as LayoutRow;
use Tbtop\Cms\Page\Models\Page;

class LayoutResolver
{
    public function __construct(
        private readonly Languages $languages,
        private readonly MediaUrlResolver $media,
        private readonly CmsCache $cache,
        private readonly FormActionBinder $forms,
        private readonly PageSpecAssembler $assembler,
    ) {}

    /**
     * `{key, data}` as the site gets it: each blocks field as a render spec
     * like the page's `render`, for <CmsRenderer>.
     *
     * @return array{key: string, data: array<string, mixed>}
     */
    public function forSite(Layout $layout, ?Page $page): array
    {
        $data = $this->bound($layout, $page);
        foreach (array_keys($layout->blockFields()) as $field) {
            $data[$field] = $this->assembler->assemble(self::blocksIn($data[$field] ?? null));
        }

        return ['key' => $layout->key(), 'data' => $data];
    }

    /**
     * Each blocks field's list, form blocks bound to $page — the
     * pre-layouts `cms.layout` shape.
     *
     * @return array<string, list<ResolvedBlock>>
     */
    public function blocks(Layout $layout, ?Page $page): array
    {
        $data = $this->bound($layout, $page);
        $blocks = [];
        foreach (array_keys($layout->blockFields()) as $field) {
            $blocks[$field] = self::blocksIn($data[$field] ?? null);
        }

        return $blocks;
    }

    /**
     * Cached per layout and locale unless the layout opts out. Blocks are cached as arrays (a host's
     * cache.serializable_classes may exclude ResolvedBlock) and form blocks
     * get `action` after the read, bound to $page: it differs per request
     * while the layout does not. rememberLive(): page links resolve against
     * the live scope.
     *
     * @return array<string, mixed>
     */
    private function bound(Layout $layout, ?Page $page): array
    {
        $locale = (string) app()->getLocale();
        $blockFields = array_keys($layout->blockFields());

        $compute = function () use ($layout, $locale, $blockFields): array {
            $data = $this->resolve($layout, $locale);
            foreach ($blockFields as $field) {
                $data[$field] = array_map(static fn (ResolvedBlock $block): array => $block->toArray(), self::blocksIn($data[$field] ?? null));
            }

            return $data;
        };

        /** @var array<string, mixed> $cached */
        $cached = $layout->cache() ? $this->cache->rememberLive("layout:{$layout->key()}:{$locale}", $compute) : $compute();

        foreach ($blockFields as $field) {
            $blocks = array_map(ResolvedBlock::fromArray(...), is_array($cached[$field] ?? null) ? $cached[$field] : []);
            $cached[$field] = $page instanceof Page ? $this->forms->bind($blocks, $page) : $blocks;
        }

        return $cached;
    }

    /**
     * resolve() of the layout from its stored values; a field never saved
     * gets its ->default().
     *
     * @return array<string, mixed>
     */
    public function resolve(Layout $layout, string $locale): array
    {
        $fallback = $this->languages->defaultLocale();
        $locales = array_column($this->languages->all(), 'locale');
        $fields = $layout->fieldMap();
        $rows = $this->rows();

        $values = [];
        $stored = isset($rows[$layout->key()]) ? $rows[$layout->key()]->data ?? [] : [];
        foreach ($fields as $name => $field) {
            $values[$name] = array_key_exists($name, $stored) ? $stored[$name] : $field->defaultValue();
        }

        $input = LocaleFlattener::flattenData($values, $locale, $fallback, $locales, TranslatablePaths::of(array_values($fields)));

        foreach (array_keys($layout->blockFields()) as $field) {
            $input[$field] = isset($rows[$layout->area($field)]) ? $rows[$layout->area($field)]->content ?? [] : [];
        }

        return $layout->resolve($input, new ResolveContext($locale, $fallback, null, $this->media));
    }

    /**
     * Stored block content of every area row, by address — FormBlockLocator
     * finds a submitted form block in any of them. Rows of a layout no
     * longer declared are included: their blocks may still be posted to.
     *
     * @return array<string, array<int, mixed>>
     */
    public function content(): array
    {
        $content = [];
        foreach ($this->rows() as $slot => $row) {
            if (is_array($row->content)) {
                $content[$slot] = $row->content;
            }
        }

        return $content;
    }

    /** @return array<string, LayoutRow> */
    private function rows(): array
    {
        if (! Schema::hasTable((new LayoutRow)->getTable())) {
            return [];
        }

        return LayoutRow::query()->get()->keyBy('slot')->all();
    }

    /** @return list<ResolvedBlock> */
    private static function blocksIn(mixed $value): array
    {
        return is_array($value) ? array_values(array_filter($value, static fn (mixed $block): bool => $block instanceof ResolvedBlock)) : [];
    }
}
