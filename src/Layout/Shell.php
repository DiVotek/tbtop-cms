<?php

declare(strict_types=1);

namespace Tbtop\Cms\Layout;

/**
 * The layout around every page (header, footer, site-wide chrome), around
 * the page type's own layout if it has one. Configured as
 * `tbtop-cms.layout.shell`; the site gets it as `cms.shell`.
 */
abstract class Shell extends Layout
{
    public const string KEY = 'shell';

    final public function key(): string
    {
        return self::KEY;
    }
}
