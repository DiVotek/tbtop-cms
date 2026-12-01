<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        if (Schema::hasColumn('tbtop_pages', 'system_key')) {
            return;
        }

        Schema::table('tbtop_pages', function (Blueprint $table): void {
            // Tbtop\Cms\Page\System\SystemPage::key(); is_system stays the
            // guard flag every lock (delete, status, type) already reads.
            $table->string('system_key')->nullable()->after('is_system')->unique();
        });

        // Existing installs: the pages PageSeeder made before keys existed.
        // Home was the one system root without an error class.
        DB::table('tbtop_pages')->where('error_class', '4xx')->update(['system_key' => 'error_4xx']);
        DB::table('tbtop_pages')->where('error_class', '5xx')->update(['system_key' => 'error_5xx']);

        $homeId = DB::table('tbtop_pages')
            ->where('is_system', true)->whereNull('parent_id')->whereNull('error_class')->whereNull('deleted_at')
            ->orderBy('id')->value('id');

        if ($homeId !== null) {
            DB::table('tbtop_pages')->where('id', $homeId)->update(['system_key' => 'home']);
        }
    }

    public function down(): void
    {
        Schema::table('tbtop_pages', function (Blueprint $table): void {
            $table->dropUnique(['system_key']);
            $table->dropColumn('system_key');
        });
    }
};
