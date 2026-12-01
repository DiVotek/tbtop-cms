<?php

declare(strict_types=1);

namespace Tbtop\Cms\Layout;

use Tbtop\Cms\Layout\Events\LayoutSaved;
use Tbtop\Cms\Layout\Models\Layout as LayoutRow;

/** Stores a Layout's own field values on the row whose slot is its key. */
class LayoutValues
{
    /**
     * Stored values for the admin form; a never-saved field is absent so the
     * form shows its ->default().
     *
     * @return array<string, mixed>
     */
    public function record(Layout $layout): array
    {
        $row = LayoutRow::query()->where('slot', $layout->key())->first();

        return array_intersect_key($row->data ?? [], $layout->dataFields());
    }

    /**
     * Fields absent from the form are left as stored; values of fields the
     * layout no longer declares are dropped.
     *
     * @param  array<string, mixed>  $form
     */
    public function save(Layout $layout, array $form): void
    {
        $fields = $layout->dataFields();
        $row = LayoutRow::query()->firstOrNew(['slot' => $layout->key()]);
        $input = $layout->beforeSave(array_intersect_key($form, $fields));

        $row->data = array_intersect_key([...($row->data ?? []), ...$input], $fields);
        $row->save();

        event(new LayoutSaved($row));
    }
}
