<?php

declare(strict_types=1);

namespace Tbtop\Cms\Page\System\Commands;

use Illuminate\Console\Command;
use Tbtop\Cms\Page\System\SystemPages;

class SyncSystemPagesCommand extends Command
{
    protected $signature = 'cms:system-pages';

    protected $description = 'Create every declared system page that does not exist yet.';

    public function handle(SystemPages $pages): int
    {
        $invalid = $pages->invalid();

        if ($invalid !== []) {
            $this->error('Fix these system pages first (type unregistered or needs a parent): ' . implode('; ', $invalid));

            return self::FAILURE;
        }

        $created = $pages->sync();

        $this->info($created === [] ? 'All system pages exist.' : 'Created: ' . implode(', ', $created));

        return self::SUCCESS;
    }
}
