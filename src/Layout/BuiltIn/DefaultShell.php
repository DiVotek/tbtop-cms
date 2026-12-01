<?php

declare(strict_types=1);

namespace Tbtop\Cms\Layout\BuiltIn;

use Tbtop\Admin\Dsl\Fields\Repeater;
use Tbtop\Admin\Dsl\S;
use Tbtop\Cms\Admin\Fields\Link;
use Tbtop\Cms\Layout\Shell;

/**
 * Header and footer settings, filled once: navigation links and a copyright
 * line. The logo and contacts are site settings already, so they are not
 * repeated here. Extend it (or Shell) for more fields or a blocks field.
 */
class DefaultShell extends Shell
{
    public function label(): string
    {
        return __('tbtop-cms::layout.shell');
    }

    public function fields(S $s): array
    {
        return [
            $s->section(['title' => __('tbtop-cms::layout.shell_fields.header')], [
                $this->links($s, 'header_links'),
            ]),
            $s->section(['title' => __('tbtop-cms::layout.shell_fields.footer')], [
                $this->links($s, 'footer_links'),
                $s->text('copyright')->label(__('tbtop-cms::layout.shell_fields.copyright'))->translatable(),
            ]),
        ];
    }

    private function links(S $s, string $name): Repeater
    {
        return $s->repeater($name)
            ->label(__("tbtop-cms::layout.shell_fields.{$name}"))
            ->fields([Link::make('link')->label(__('tbtop-cms::layout.shell_fields.link'))]);
    }
}
