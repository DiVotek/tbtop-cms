<?php

declare(strict_types=1);

namespace Tbtop\Cms\Tests\Golden\Host;

use Tbtop\Cms\Page\System\SystemPage;

/** A host system page of a host page type: slug from its name, not indexable. */
final class CartPage extends SystemPage
{
    public function key(): string
    {
        return 'cart';
    }

    public function name(): string
    {
        return 'Shopping cart';
    }

    public function type(): string
    {
        return 'landing';
    }

    public function isIndexable(): bool
    {
        return false;
    }
}
