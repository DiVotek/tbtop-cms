<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

// MySQL and MariaDB only; SQLite and Postgres already behave this way.
// - sort_order was unsigned, so a server in strict mode refused -1 (error
//   1264) although a negative order is how an editor lifts a page or a
//   language above the rest.
// - The default collations ignore case and accents: /ABOUT served the page at
//   /about, a redirect from "old" caught /OLD, and unique(locale, path)
//   refused "Old" next to "old" or "café" next to "cafe". utf8mb4_bin
//   compares the bytes, as the other databases do.
// Both changes only loosen what the columns accept, so they pass on any
// existing data.
return new class extends Migration
{
    public function up(): void
    {
        if (! in_array(DB::getDriverName(), ['mysql', 'mariadb'], true)) {
            return;
        }

        foreach (['tbtop_pages', 'tbtop_languages'] as $table) {
            Schema::table($table, function (Blueprint $table): void {
                $table->integer('sort_order')->default(0)->change();
            });
        }

        Schema::table('tbtop_page_slugs', function (Blueprint $table): void {
            $table->string('path', 600)->charset('utf8mb4')->collation('utf8mb4_bin')->change();
        });

        Schema::table('tbtop_redirects', function (Blueprint $table): void {
            $table->string('from_path', 600)->charset('utf8mb4')->collation('utf8mb4_bin')->change();
        });
    }

    // No way back: an unsigned column refuses the rows already at -1, and the
    // old collation refuses paths that differ only in case.
    public function down(): void {}
};
