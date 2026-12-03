<?php

declare(strict_types=1);

namespace Tbtop\Cms\Admin\Fields;

use Tbtop\Admin\Dsl\Fields\Field;

/**
 * `$s->blocks('footer')` — a list of blocks an editor composes, inside a
 * Layout's fields(). Each one is stored as its own block area (a
 * tbtop_layouts row addressed `{layout}.{field}`) and edited in the block
 * editor, not in the layout's form; the site gets `list<ResolvedBlock>`.
 * Only Layout and Shell forms support it.
 */
final class Blocks extends Field
{
    public function helperTextValue(): ?string
    {
        $text = $this->resolvedOpt('helperText');

        return is_string($text) && $text !== '' ? $text : null;
    }

    protected function kind(): string
    {
        return 'blocks';
    }
}
