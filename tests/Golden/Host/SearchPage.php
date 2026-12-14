<?php

declare(strict_types=1);

namespace Tbtop\Cms\Tests\Golden\Host;

use Tbtop\Cms\Page\System\SystemPage;

/** A host system page with its own slug, blocks and Layout over its type's. */
final class SearchPage extends SystemPage
{
    protected ?string $layout = PromoLayout::class;

    public function key(): string
    {
        return 'search';
    }

    public function name(): string
    {
        return 'Search';
    }

    public function slug(): string
    {
        return 'find';
    }

    public function content(): array
    {
        return [['kind' => 'faq', 'data' => ['heading' => ['en' => 'Search tips']]]];
    }
}
