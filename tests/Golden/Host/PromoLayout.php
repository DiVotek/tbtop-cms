<?php

declare(strict_types=1);

namespace Tbtop\Cms\Tests\Golden\Host;

use Tbtop\Admin\Dsl\S;
use Tbtop\Cms\Admin\Fields\Blocks;
use Tbtop\Cms\Layout\Layout;

/** The golden host's one Layout: a translatable text field and a blocks field. */
final class PromoLayout extends Layout
{
    public function key(): string
    {
        return 'promo';
    }

    public function label(): string
    {
        return 'Promo';
    }

    public function fields(S $s): array
    {
        return [
            $s->text('tagline')->translatable(),
            Blocks::make('banner'),
        ];
    }
}
