<?php

declare(strict_types=1);

namespace Tbtop\Cms\Admin\Pages;

use Illuminate\Support\Carbon;
use Tbtop\Admin\Dsl\Column;
use Tbtop\Admin\Dsl\Node;
use Tbtop\Admin\Dsl\S;
use Tbtop\Admin\Pages\Page as AdminPage;
use Tbtop\Cms\Admin\Pages\Support\LayoutsTableQuery;
use Tbtop\Cms\Admin\Support\CmsAbilities;

class LayoutPage extends AdminPage
{
    public static function path(): string
    {
        return 'layout';
    }

    /** @return array<string, mixed>|null */
    public static function nav(): ?array
    {
        return [
            'group' => 'design',
            'label' => __('tbtop-cms::nav.items.layout'),
            'order' => 20,
            'icon' => 'panels-top-left',
        ];
    }

    #[\Override]
    public static function can(): ?string
    {
        return CmsAbilities::for('tbtop-cms.design');
    }

    #[\Override]
    public function title(): string
    {
        return __('tbtop-cms::layout.title');
    }

    #[\Override]
    public function subtitle(): ?string
    {
        return __('tbtop-cms::layout.subtitle');
    }

    /** @return list<array{label: string, url?: string}> */
    #[\Override]
    public function breadcrumbs(): array
    {
        return [
            ['label' => __('tbtop-cms::nav.groups.design')],
            ['label' => __('tbtop-cms::nav.items.layout')],
        ];
    }

    public function view(S $s): Node
    {
        $table = $s->table('layouts')
            ->query(static fn () => LayoutsTableQuery::build())
            ->columns([
                Column::make('label')->label(__('tbtop-cms::layout.columns.layout'))->emphasized()->searchable(),
                Column::make('description')->label(__('tbtop-cms::layout.columns.description'))->muted()->wrap(),
                Column::make('used_by')->label(__('tbtop-cms::layout.columns.used_by'))->wrap(),
                Column::make('areas')->label(__('tbtop-cms::layout.columns.areas')),
                Column::make('updated_at')->label(__('tbtop-cms::layout.columns.updated'))->muted()
                    ->formatUsing(static fn (mixed $value): string => is_string($value) && $value !== '' ? Carbon::parse($value)->diffForHumans() : '—'),
            ])
            ->defaultSort('sort', 'asc')
            ->toolbar(false)
            ->recordUrl(static fn (object $row): string => route('tbtop.cms.layout-fields-page', ['layout' => (string) ($row->layout_key ?? '')]));

        return $s->stack([$table]);
    }
}
