<?php

declare(strict_types=1);

namespace Tbtop\Cms\Layout;

/** The default Shell's block areas, addressed `{layout}.{field}` like every Layout blocks field. */
class Slots
{
    public const HEADER = 'shell.header';

    public const FOOTER = 'shell.footer';

    /** @return list<string> */
    public static function all(): array
    {
        return [self::HEADER, self::FOOTER];
    }
}
