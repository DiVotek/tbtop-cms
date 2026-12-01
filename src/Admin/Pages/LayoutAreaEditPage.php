<?php

declare(strict_types=1);

namespace Tbtop\Cms\Admin\Pages;

use Tbtop\Admin\Actions\ActionCtx;
use Tbtop\Admin\Actions\Effects;
use Tbtop\Admin\Dsl\ActionBuilder;
use Tbtop\Admin\Dsl\Node;
use Tbtop\Admin\Dsl\S;
use Tbtop\Admin\Pages\Page;
use Tbtop\Cms\Admin\Pages\Support\LayoutEditBlocks;
use Tbtop\Cms\Admin\Pages\Support\LayoutEditBlockTabs;
use Tbtop\Cms\Admin\Pages\Support\LayoutForm;
use Tbtop\Cms\Admin\Pages\Support\ProblemBlocks;
use Tbtop\Cms\Admin\Pages\Support\ProblemBlocksAction;
use Tbtop\Cms\Admin\Support\CmsAbilities;
use Tbtop\Cms\Admin\Support\EditFooter;
use Tbtop\Cms\Layout\Layout as CmsLayout;
use Tbtop\Cms\Layout\Layouts;
use Tbtop\Cms\Layout\Models\Layout;

class LayoutAreaEditPage extends Page
{
    public static function path(): string
    {
        return 'layout/{slot}/edit';
    }

    #[\Override]
    public static function can(): ?string
    {
        return CmsAbilities::for('tbtop-cms.design');
    }

    #[\Override]
    public function title(): string
    {
        return __('tbtop-cms::layout.edit_title', ['slot' => LayoutForm::label($this->slot())]);
    }

    /** @return list<array{label: string, url?: string}> */
    #[\Override]
    public function breadcrumbs(): array
    {
        return [
            ['label' => __('tbtop-cms::nav.groups.design')],
            ['label' => __('tbtop-cms::nav.items.layout'), 'url' => route('tbtop.cms.layout-page')],
            ['label' => $this->cmsLayout()->label(), 'url' => $this->listUrl()],
            ['label' => $this->title()],
        ];
    }

    public function view(S $s): Node
    {
        $slot = $this->slot();
        $layout = $this->layoutRow($slot);
        $footer = EditFooter::build($s, $this->listUrl(), $this->saveAction($s));

        $problemBlocks = ProblemBlocksAction::build(
            $s,
            'layout',
            ProblemBlocks::of(LayoutEditBlocks::blocks($layout)),
            false,
            fn (ActionCtx $ctx, string $id): Effects => $this->deleteProblemRow($ctx, $slot, $id),
        );

        $form = $s->form('layoutEditor', [
            ...($problemBlocks !== null ? [$s->flex([$s->spacer(), $problemBlocks])] : []),
            $s->tabs(LayoutEditBlockTabs::build($s, $slot, $layout)),
            $footer,
        ])
            ->record(LayoutEditBlockTabs::recordValues($layout))
            ->onSubmit($this->save(...));

        return $s->stack([$form]);
    }

    private function saveAction(S $s): ActionBuilder
    {
        return $s->action('save')->label(__('tbtop-cms::layout.actions.save'))
            ->color('primary')->keybinding('mod+s')->submit('layoutEditor');
    }

    private function save(ActionCtx $ctx): Effects
    {
        $slot = $this->slot();
        $rows = LayoutEditBlocks::toRows($ctx->form, $this->layoutRow($slot));

        LayoutForm::save([...$ctx->form, 'content' => $rows], $slot);

        return Effects::make()->notify(__('tbtop-cms::layout.actions.saved'));
    }

    private function deleteProblemRow(ActionCtx $ctx, string $slot, string $id): Effects
    {
        LayoutEditBlockTabs::removeRow($ctx->form, $slot, $id);

        return Effects::make()->closeModal()->notify(__('tbtop-cms::pages.problem_blocks.deleted'))
            ->redirect(route('tbtop.cms.layout-area-edit-page', ['slot' => $slot]));
    }

    private function slot(): string
    {
        $slot = request()->route('slot');
        $slot = is_string($slot) ? $slot : '';

        abort_unless(array_key_exists($slot, app(Layouts::class)->areas()), 404);

        return $slot;
    }

    private function layoutRow(string $slot): ?Layout
    {
        return Layout::query()->where('slot', $slot)->first();
    }

    /** Back to the layout the area belongs to. */
    private function listUrl(): string
    {
        return route('tbtop.cms.layout-edit-page', ['layout' => $this->cmsLayout()->key()]);
    }

    private function cmsLayout(): CmsLayout
    {
        return app(Layouts::class)->areas()[$this->slot()][0];
    }
}
