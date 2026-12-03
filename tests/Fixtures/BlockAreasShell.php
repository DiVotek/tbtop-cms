<?php

declare(strict_types=1);

namespace Tbtop\Cms\Tests\Fixtures;

use Tbtop\Admin\Dsl\S;
use Tbtop\Cms\Admin\Fields\Blocks;
use Tbtop\Cms\Layout\Shell;

/** The suite's Shell: header and footer blocks fields, so every test has two block areas to edit and render. */
class BlockAreasShell extends Shell
{
    public const string HEADER = 'shell.header';

    public const string FOOTER = 'shell.footer';

    public function label(): string
    {
        return 'Shell';
    }

    public function fields(S $s): array
    {
        return [
            Blocks::make('header')->label('Header'),
            Blocks::make('footer')->label('Footer'),
        ];
    }
}
