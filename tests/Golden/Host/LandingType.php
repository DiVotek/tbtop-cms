<?php

declare(strict_types=1);

namespace Tbtop\Cms\Tests\Golden\Host;

use Tbtop\Cms\Page\Types\BasePageType;

/** A plain page type that names the golden host's Layout. */
final class LandingType extends BasePageType
{
    protected ?string $layout = PromoLayout::class;

    public function key(): string
    {
        return 'landing';
    }
}
