<?php

declare(strict_types=1);

namespace Tbtop\Cms\Admin\Pages;

use Tbtop\Admin\Actions\ActionCtx;
use Tbtop\Admin\Actions\Effects;
use Tbtop\Admin\Dsl\Node;
use Tbtop\Admin\Dsl\S;
use Tbtop\Admin\Pages\Page;
use Tbtop\Cms\Admin\Support\CmsAbilities;
use Tbtop\Cms\Admin\Support\EditFooter;
use Tbtop\Cms\Settings\Groups\SettingsGroup;
use Tbtop\Cms\Settings\Groups\SettingsGroups;

/** The admin page of one SettingsGroup; its menu entries come from CmsPanel. */
class SettingsGroupPage extends Page
{
    public static function path(): string
    {
        return 'settings/{group}';
    }

    #[\Override]
    public static function can(): ?string
    {
        return CmsAbilities::for('tbtop-cms.settings');
    }

    #[\Override]
    public function title(): string
    {
        return $this->group()->label();
    }

    #[\Override]
    public function subtitle(): ?string
    {
        return $this->group()->description();
    }

    /** @return list<array{label: string, url?: string}> */
    #[\Override]
    public function breadcrumbs(): array
    {
        return [
            ['label' => __('tbtop-cms::nav.groups.settings')],
            ['label' => $this->title()],
        ];
    }

    public function view(S $s): Node
    {
        $group = $this->group();
        $save = $s->action('save')->label(__('tbtop-cms::settings.common.save'))
            ->color('primary')->keybinding('mod+s')->submit();

        $form = $s->form('settingsGroup', [
            ...$group->fields($s),
            EditFooter::build($s, self::url(['group' => $group->key()]), $save),
        ])
            ->record(app(SettingsGroups::class)->record($group))
            ->onSubmit(function (ActionCtx $ctx) use ($group): Effects {
                app(SettingsGroups::class)->save($group, $ctx->form);

                return Effects::make()->notify(__('tbtop-cms::settings.common.saved'));
            });

        return $s->stack([$form]);
    }

    private function group(): SettingsGroup
    {
        $key = request()->route('group');
        $groups = app(SettingsGroups::class);

        abort_unless(is_string($key) && $groups->has($key), 404);

        return $groups->get($key);
    }
}
