<?php

declare(strict_types=1);

namespace Tbtop\Cms\Admin\Pages;

use Tbtop\Admin\Actions\ActionCtx;
use Tbtop\Admin\Actions\Effects;
use Tbtop\Admin\Dsl\Node;
use Tbtop\Admin\Dsl\RecordDefaults;
use Tbtop\Admin\Dsl\S;
use Tbtop\Admin\Pages\Page;
use Tbtop\Cms\Admin\Fields\Blocks;
use Tbtop\Cms\Admin\Pages\Support\LayoutSlotCard;
use Tbtop\Cms\Admin\Support\CmsAbilities;
use Tbtop\Cms\Admin\Support\EditFooter;
use Tbtop\Cms\Layout\Layout;
use Tbtop\Cms\Layout\Layouts;
use Tbtop\Cms\Layout\LayoutValues;

/** A Layout: cards of its blocks fields (each edited on LayoutEditPage), then its own fields. */
class LayoutFieldsPage extends Page
{
    public static function path(): string
    {
        return 'layout/{layout}/fields';
    }

    #[\Override]
    public static function can(): ?string
    {
        return CmsAbilities::for('tbtop-cms.design');
    }

    #[\Override]
    public function title(): string
    {
        return $this->cmsLayout()->label();
    }

    #[\Override]
    public function subtitle(): ?string
    {
        return $this->cmsLayout()->description();
    }

    /** @return list<array{label: string, url?: string}> */
    #[\Override]
    public function breadcrumbs(): array
    {
        return [
            ['label' => __('tbtop-cms::nav.groups.design')],
            ['label' => __('tbtop-cms::nav.items.layout'), 'url' => route('tbtop.cms.layout-page')],
            ['label' => $this->title()],
        ];
    }

    public function view(S $s): Node
    {
        $layout = $this->cmsLayout();
        $values = app(LayoutValues::class);
        $save = $s->action('save')->label(__('tbtop-cms::layout.actions.save'))
            ->color('primary')->keybinding('mod+s')->submit();

        $fields = $layout->fields($s);
        // The admin client has no `blocks` kind: drop those fields from the wire.
        foreach (RecordDefaults::topLevelFields($fields) as $field) {
            if ($field instanceof Blocks) {
                $field->when(false);
            }
        }

        $form = $s->form('layoutFields', [
            ...$fields,
            EditFooter::build($s, route('tbtop.cms.layout-page'), $save),
        ])
            ->record($values->record($layout))
            ->onSubmit(function (ActionCtx $ctx) use ($layout, $values): Effects {
                $values->save($layout, $ctx->form);

                return Effects::make()->notify(__('tbtop-cms::layout.actions.saved'));
            });

        $areas = array_map(
            static fn (string $field): Node => LayoutSlotCard::build($s, $layout->area($field)),
            array_keys($layout->blockFields()),
        );

        return $s->stack([
            ...($areas === [] ? [] : [$s->section(['title' => __('tbtop-cms::layout.areas_title')], [
                $s->grid(['cols' => ['md' => 2], 'gap' => 4], $areas),
            ])]),
            ...($layout->dataFields() === [] ? [] : [$form]),
        ], ['class' => 'gap-6']);
    }

    private function cmsLayout(): Layout
    {
        $key = request()->route('layout');
        $layouts = app(Layouts::class);

        abort_unless(is_string($key) && $layouts->has($key), 404);

        return $layouts->get($key);
    }
}
