<?php

declare(strict_types=1);

namespace Tbtop\Cms\Health\Checks;

use Tbtop\Cms\Health\HealthCheck;
use Tbtop\Cms\Health\HealthCheckResult;
use Tbtop\Cms\Health\HealthStatus;
use Tbtop\Cms\Layout\Layouts;
use Tbtop\Cms\Layout\Models\Layout;
use Tbtop\Cms\Layout\Shell;

/** Stored `shell.<field>` blocks the Shell has no field for: the site drops them silently, the rows stay. */
final class OrphanedShellBlocksCheck implements HealthCheck
{
    private const string KEYS = 'tbtop-cms::health.checks.orphaned_shell_blocks.';

    public function __construct(private readonly Layouts $layouts) {}

    public function id(): string
    {
        return 'orphaned_shell_blocks';
    }

    public function run(): HealthCheckResult
    {
        $declared = array_keys($this->layouts->shell()->blockFields());

        $orphaned = Layout::query()
            ->where('slot', 'like', Shell::KEY . '.%')
            ->orderBy('slot')
            ->get(['slot', 'content'])
            ->filter(static fn (Layout $row): bool => $row->content !== null && $row->content !== [])
            ->map(static fn (Layout $row): string => substr($row->slot, strlen(Shell::KEY) + 1))
            ->reject(static fn (string $field): bool => in_array($field, $declared, true))
            ->values()
            ->all();

        if ($orphaned === []) {
            return $this->result(HealthStatus::Ok, 'ok');
        }

        return $this->result(HealthStatus::Warning, 'warning', ['fields' => implode(', ', $orphaned)]);
    }

    /** @param array<string, string> $replace */
    private function result(HealthStatus $status, string $message, array $replace = []): HealthCheckResult
    {
        return new HealthCheckResult(
            checkId: $this->id(),
            status: $status,
            labelKey: self::KEYS . 'label',
            messageKey: self::KEYS . $message,
            messageReplace: $replace,
            hintKey: $status === HealthStatus::Ok ? null : self::KEYS . 'hints.' . $message,
        );
    }
}
