<?php

declare(strict_types=1);

namespace Tbtop\Cms\Admin\Pages\Support;

use Illuminate\Database\Query\Builder;
use Illuminate\Support\Facades\DB;
use Tbtop\Cms\Layout\Layouts;
use Tbtop\Cms\Layout\Models\Layout as LayoutRow;
use Tbtop\Cms\Layout\Shell;

/**
 * The declared layouts as table rows. Layouts live in code, and
 * TableBuilder::query() takes only a real query Builder, so the rows are a
 * `union all` of literal selects on the default connection: sorting and
 * search still run in SQL, on every driver.
 */
final class LayoutsTableQuery
{
    public static function build(): Builder
    {
        $layouts = app(Layouts::class);
        $updated = self::updatedAt();

        $union = null;
        foreach (array_values($layouts->all()) as $i => $layout) {
            $usedBy = $layout instanceof Shell ? __('tbtop-cms::layout.used_by_all') : implode(', ', $layouts->usedBy($layout));
            $select = DB::query()->selectRaw('? as id, ? as layout_key, ? as label, ? as description, ? as used_by, ? as areas, ? as updated_at, ? as sort', [
                $i + 1,
                $layout->key(),
                $layout->label(),
                $layout->description() ?? '',
                $usedBy,
                count($layout->blockFields()),
                $updated[$layout->key()] ?? null,
                $i,
            ]);
            $union = $union === null ? $select : $union->unionAll($select);
        }

        return DB::query()->fromSub($union ?? DB::query()->selectRaw('1 as id')->whereRaw('1 = 0'), 'layouts');
    }

    /**
     * Last save of a layout's own fields or any of its areas, by layout key.
     *
     * @return array<string, string>
     */
    private static function updatedAt(): array
    {
        $latest = [];
        foreach (LayoutRow::query()->get(['slot', 'updated_at']) as $row) {
            $key = explode('.', (string) $row->slot, 2)[0];
            $at = (string) $row->updated_at;
            if ($at > ($latest[$key] ?? '')) {
                $latest[$key] = $at;
            }
        }

        return $latest;
    }
}
