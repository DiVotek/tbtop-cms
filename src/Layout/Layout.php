<?php

declare(strict_types=1);

namespace Tbtop\Cms\Layout;

use Tbtop\Admin\Dsl\Fields\Field;
use Tbtop\Admin\Dsl\Node;
use Tbtop\Admin\Dsl\RecordDefaults;
use Tbtop\Admin\Dsl\S;
use Tbtop\Admin\Dsl\TextBlock;
use Tbtop\Cms\Admin\Fields\Blocks;
use Tbtop\Cms\Block\ResolveContext;
use Tbtop\Cms\Block\Support\FormResolver;

/**
 * What wraps a page, like a Blade layout: its own fields, filled once for
 * every page that uses it. A page type picks one with layout(); the Shell
 * wraps every page. The site gets resolve()'s output as `page.layout.data`
 * (`cms.shell.data` for the Shell) and renders the React layout registered
 * under key().
 *
 * Fields are the Block::form() DSL plus `$s->blocks('sidebar')`: a block
 * list edited in the block editor and resolved to `list<ResolvedBlock>`.
 *
 * Register a class in `tbtop-cms.layout.layouts`.
 */
abstract class Layout
{
    /** @var array<string, Field>|null */
    private ?array $fieldMap = null;

    /** Matches the React layout and the page types' layout(). Stored: renaming it loses the saved values. */
    abstract public function key(): string;

    abstract public function label(): string;

    /** @return list<Field|Node|TextBlock> */
    abstract public function fields(S $s): array;

    public function description(): ?string
    {
        return null;
    }

    /**
     * The site's `data`, from the stored values flattened to the locale and
     * each blocks field already resolved. Like Block::resolve(): every field
     * by its kind unless overridden.
     *
     * @param  array<string, mixed>  $input
     * @return array<string, mixed>
     */
    public function resolve(array $input, ResolveContext $ctx): array
    {
        return (new FormResolver)->resolve(array_values($this->fieldMap()), $input, $ctx);
    }

    /**
     * False resolves on every request instead of once per locale, so
     * resolve() may read the visitor (a cart, the signed-in user). Leave the
     * cache on for anything the same for every visitor.
     */
    public function cache(): bool
    {
        return true;
    }

    /** @return array<string, Field> top-level fields by name, layout containers looked through */
    final public function fieldMap(): array
    {
        if ($this->fieldMap !== null) {
            return $this->fieldMap;
        }

        $map = [];
        foreach (RecordDefaults::topLevelFields($this->fields(new S)) as $field) {
            $map[$field->name] = $field;
        }

        return $this->fieldMap = $map;
    }

    /**
     * Runs on the submitted field values before they are stored: normalize
     * them, or throw a ValidationException to reject the save.
     *
     * @param  array<string, mixed>  $input
     * @return array<string, mixed>
     */
    public function beforeSave(array $input): array
    {
        return $input;
    }

    /** @return array<string, Field> fields stored on the layout itself, i.e. all but blocks fields */
    final public function dataFields(): array
    {
        return array_filter($this->fieldMap(), static fn (Field $field): bool => ! $field instanceof Blocks);
    }

    /** @return array<string, Blocks> */
    final public function blockFields(): array
    {
        return array_filter($this->fieldMap(), static fn (Field $field): bool => $field instanceof Blocks);
    }

    /** The tbtop_layouts row that stores a blocks field's list. */
    final public function area(string $field): string
    {
        return $this->key() . '.' . $field;
    }
}
