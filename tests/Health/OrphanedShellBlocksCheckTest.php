<?php

declare(strict_types=1);

use Illuminate\Foundation\Testing\RefreshDatabase;
use Tbtop\Cms\Health\HealthCheckRunner;
use Tbtop\Cms\Health\HealthStatus;
use Tbtop\Cms\Layout\BuiltIn\DefaultShell;
use Tbtop\Cms\Layout\Layouts;
use Tbtop\Cms\Layout\Models\Layout;

uses(RefreshDatabase::class);

function orphanedShellBlocksResult(): object
{
    return collect((new HealthCheckRunner)->run()->results)->firstWhere('checkId', 'orphaned_shell_blocks');
}

function orphanedShellBlocksUseShell(string $class): void
{
    config()->set('tbtop-cms.layout.shell', $class);
    app()->forgetInstance(Layouts::class);
}

it('passes when the Shell declares a blocks field for every stored shell row', function (): void {
    Layout::query()->create(['slot' => 'shell.header', 'content' => [['type' => 'Hero', 'data' => []]]]);

    expect(orphanedShellBlocksResult()->status)->toBe(HealthStatus::Ok);
});

it('warns about stored header and footer blocks the Shell no longer renders', function (): void {
    orphanedShellBlocksUseShell(DefaultShell::class);
    Layout::query()->create(['slot' => 'shell.header', 'content' => [['type' => 'Hero', 'data' => []]]]);
    Layout::query()->create(['slot' => 'shell.footer', 'content' => [['type' => 'Faq', 'data' => []]]]);

    $result = orphanedShellBlocksResult();

    expect($result->status)->toBe(HealthStatus::Warning)
        ->and($result->messageReplace)->toBe(['fields' => 'footer, header']);
});

it('ignores an empty shell row and the Shell\'s own data row', function (): void {
    orphanedShellBlocksUseShell(DefaultShell::class);
    Layout::query()->create(['slot' => 'shell.header', 'content' => []]);
    Layout::query()->create(['slot' => 'shell', 'data' => ['logo' => null]]);

    expect(orphanedShellBlocksResult()->status)->toBe(HealthStatus::Ok);
});
