<?php

declare(strict_types=1);

namespace Tbtop\Cms\Admin\Pages;

use Tbtop\Admin\Dsl\Node;
use Tbtop\Admin\Dsl\S;
use Tbtop\Admin\Pages\Page as AdminPage;
use Tbtop\Cms\Admin\Pages\Support\LayoutSlotCard;
use Tbtop\Cms\Admin\Support\CmsAbilities;
use Tbtop\Cms\Layout\Layouts;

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
        $sections = [];
        foreach (app(Layouts::class)->all() as $layout) {
            $cards = array_map(
                static fn (string $field): Node => LayoutSlotCard::build($s, $layout->area($field)),
                array_keys($layout->blockFields()),
            );

            $sections[] = $s->stack([
                $s->flex([
                    $s->displayText($layout->label())->variant('heading'),
                    ...($layout->dataFields() === [] ? [] : [
                        $s->action('fields-' . $layout->key())->label(__('tbtop-cms::layout.actions.edit_fields'))
                            ->url(route('tbtop.cms.layout-fields-page', ['layout' => $layout->key()])),
                    ]),
                ], justify: 'between', align: 'center'),
                ...($layout->description() === null ? [] : [$s->displayText($layout->description())->variant('muted')]),
                ...($cards === [] ? [] : [$s->grid(['cols' => ['md' => 2], 'gap' => 4], $cards)]),
            ], ['class' => 'gap-3']);
        }

        return $s->stack($sections, ['class' => 'gap-8']);
    }
}
