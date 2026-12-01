<?php

declare(strict_types=1);

namespace Tbtop\Cms\Layout\BuiltIn;

use Tbtop\Admin\Dsl\S;
use Tbtop\Cms\Admin\Fields\Blocks;
use Tbtop\Cms\Layout\Shell;

/** Header and footer block lists — the shell every site had before layouts were declared. */
class DefaultShell extends Shell
{
    public function label(): string
    {
        return __('tbtop-cms::layout.shell');
    }

    public function fields(S $s): array
    {
        return [
            Blocks::make('header')->label(__('tbtop-cms::layout.slots.header')),
            Blocks::make('footer')->label(__('tbtop-cms::layout.slots.footer')),
        ];
    }
}
