<?php

declare(strict_types=1);

namespace Tbtop\Cms\Database\Seeders;

use Illuminate\Database\Seeder;
use Tbtop\Cms\Page\System\SystemPages;

/** Creates every declared system page that has no row yet (home and the error pages included). */
class PageSeeder extends Seeder
{
    public function run(): void
    {
        app(SystemPages::class)->sync();
    }
}
