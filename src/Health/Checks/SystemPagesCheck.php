<?php

declare(strict_types=1);

namespace Tbtop\Cms\Health\Checks;

use Tbtop\Cms\Health\HealthCheck;
use Tbtop\Cms\Health\HealthCheckResult;
use Tbtop\Cms\Health\HealthStatus;
use Tbtop\Cms\Page\System\SystemPages;

final class SystemPagesCheck implements HealthCheck
{
    private const string KEYS = 'tbtop-cms::health.checks.system_pages.';

    public function __construct(private readonly SystemPages $pages) {}

    public function id(): string
    {
        return 'system_pages';
    }

    public function run(): HealthCheckResult
    {
        $invalid = $this->pages->invalid();

        if ($invalid !== []) {
            return $this->result(HealthStatus::Error, 'invalid', ['pages' => implode('; ', $invalid)]);
        }

        $missing = $this->pages->missing();

        if ($missing !== []) {
            return $this->result(HealthStatus::Error, 'missing', ['pages' => implode(', ', $missing)]);
        }

        return $this->result(HealthStatus::Ok, 'ok');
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
