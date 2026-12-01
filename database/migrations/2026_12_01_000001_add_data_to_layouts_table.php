<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    /** The header/footer slots became the default Shell's blocks fields. */
    private const array MOVES = ['header' => 'shell.header', 'footer' => 'shell.footer'];

    public function up(): void
    {
        if (! Schema::hasColumn('tbtop_layouts', 'data')) {
            Schema::table('tbtop_layouts', function (Blueprint $table): void {
                // A layout's own field values, on the row whose slot is the layout key;
                // a blocks field keeps its list in `content` on a `{layout}.{field}` row.
                $table->json('data')->nullable()->after('content');
            });
        }

        foreach (self::MOVES as $from => $to) {
            DB::table('tbtop_layouts')->where('slot', $from)->update(['slot' => $to]);
        }
    }

    public function down(): void
    {
        foreach (self::MOVES as $from => $to) {
            DB::table('tbtop_layouts')->where('slot', $to)->update(['slot' => $from]);
        }

        Schema::table('tbtop_layouts', function (Blueprint $table): void {
            $table->dropColumn('data');
        });
    }
};
