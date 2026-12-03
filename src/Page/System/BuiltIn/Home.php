<?php

declare(strict_types=1);

namespace Tbtop\Cms\Page\System\BuiltIn;

use Tbtop\Cms\Page\System\SystemPage;
use Tbtop\Cms\Page\System\SystemPages;

/** The site root, served at `/`: its slug is always empty. */
class Home extends SystemPage
{
    public function key(): string
    {
        return SystemPages::HOME;
    }

    public function name(): string
    {
        return (string) config('tbtop-cms.pages.home.name', 'Home');
    }
}
