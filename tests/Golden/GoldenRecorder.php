<?php

declare(strict_types=1);

namespace Tbtop\Cms\Tests\Golden;

use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\File;
use Illuminate\Support\Facades\Schema;
use Illuminate\Testing\TestResponse;
use RuntimeException;
use Symfony\Component\HttpFoundation\Response;

/**
 * Writes or checks one scenario of golden fixtures: input.json (the tbtop_
 * rows the scenario seeded) and one JSON file per captured request. Format:
 * tests/Golden/fixtures/README.md. UPDATE_GOLDEN=1 rewrites the files;
 * otherwise a difference fails the test.
 */
final class GoldenRecorder
{
    public const string DIR = __DIR__ . '/fixtures';

    public const int FORMAT = 1;

    /** Response headers a port must reproduce; the rest is framework noise. */
    private const array HEADERS = ['content-type', 'location', 'link', 'x-robots-tag', 'cache-control'];

    /** Write-side history a reader never loads: left out of input.json. */
    private const array SKIP_TABLES = ['tbtop_page_revisions'];

    /** @var array<string, string> file name => JSON */
    private array $files = [];

    public function __construct(private readonly string $scenario) {}

    /**
     * Snapshot of every non-empty tbtop_ table plus the host tables named in $hostTables (users, Sanctum tokens).
     *
     * @param  list<string>  $hostTables
     */
    public function input(string $now, array $hostTables = []): void
    {
        $this->files['input.json'] = $this->encode(['format' => self::FORMAT, 'now' => $now, 'tables' => $this->tables(null, $hostTables)]);
    }

    /**
     * Rows ordered by their first column: every non-empty tbtop_ table, or only $only.
     *
     * @param  list<string>|null  $only
     * @param  list<string>  $hostTables
     * @return array<string, list<array<string, mixed>>>
     */
    private function tables(?array $only, array $hostTables = []): array
    {
        $tables = [];
        foreach (Schema::getTableListing() as $table) {
            $table = str_contains($table, '.') ? substr($table, strrpos($table, '.') + 1) : $table;
            $wanted = $only === null
                ? (str_starts_with($table, 'tbtop_') && ! in_array($table, self::SKIP_TABLES, true)) || in_array($table, $hostTables, true)
                : in_array($table, $only, true);
            if (! $wanted) {
                continue;
            }
            $query = DB::table($table)->orderBy(Schema::getColumnListing($table)[0]);
            // Migration bookkeeping, stamped with the wall clock before the scenario froze time.
            if ($table === 'tbtop_settings') {
                $query->where('key', 'not like', 'internal.%');
            }
            $rows = $query->get()->map(static fn (object $row): array => (array) $row)->all();
            if ($rows !== [] || $only !== null) {
                $tables[$table] = $rows;
            }
        }
        ksort($tables);

        return $tables;
    }

    /**
     * @param  array<string, string>  $headers  request headers that matter (Accept, X-Inertia, Authorization)
     * @param  array<string, mixed>|null  $body
     * @param  TestResponse<Response>  $response
     * @param  list<string>  $after  tables whose rows the request changed: saved under `db` as they are after it
     */
    public function capture(string $case, string $method, string $uri, array $headers, ?array $body, TestResponse $response, array $after = []): void
    {
        if ($response->getStatusCode() >= 500) {
            throw new RuntimeException("{$case}: {$method} {$uri} failed: " . $response->exception?->getMessage());
        }

        $this->files["{$case}.json"] = $this->encode([
            'format' => self::FORMAT,
            'request' => array_filter(['method' => $method, 'uri' => $uri, 'headers' => $headers ?: null, 'body' => $body]),
            'response' => [
                'status' => $response->getStatusCode(),
                'headers' => $this->headers($response),
                'body' => $this->body($response),
            ],
            ...($after === [] ? [] : ['db' => $this->tables($after)]),
        ]);
    }

    /**
     * A console command the scenario ran (a port runs it on the same
     * database, before the requests): its exit code and the tables it wrote.
     *
     * @param  list<string>  $after
     */
    public function command(string $case, string $command, int $exit, array $after): void
    {
        $this->files["{$case}.json"] = $this->encode([
            'format' => self::FORMAT,
            'request' => ['method' => 'COMMAND', 'uri' => $command],
            'response' => ['status' => $exit],
            'db' => $this->tables($after),
        ]);
    }

    /**
     * Writes the scenario (UPDATE_GOLDEN=1) or returns the files that differ from the committed ones.
     *
     * @return list<string>
     */
    public function finish(): array
    {
        $dir = self::DIR . '/' . $this->scenario;

        if (getenv('UPDATE_GOLDEN') === '1') {
            File::deleteDirectory($dir);
            File::ensureDirectoryExists($dir);
            foreach ($this->files as $name => $json) {
                file_put_contents("{$dir}/{$name}", $json);
            }

            return [];
        }

        $committed = is_dir($dir) ? array_map('basename', glob("{$dir}/*.json") ?: []) : [];
        $stale = array_values(array_diff($committed, array_keys($this->files)));
        foreach ($this->files as $name => $json) {
            if (! is_file("{$dir}/{$name}") || file_get_contents("{$dir}/{$name}") !== $json) {
                $stale[] = $name;
            }
        }
        sort($stale);

        return $stale;
    }

    /**
     * @param  TestResponse<Response>  $response
     * @return array<string, string>
     */
    private function headers(TestResponse $response): array
    {
        $out = [];
        foreach (self::HEADERS as $name) {
            $value = $response->headers->get($name);
            if ($value !== null) {
                $out[$name] = $value;
            }
        }

        return $out;
    }

    /** @param  TestResponse<Response>  $response */
    private function body(TestResponse $response): mixed
    {
        // A redirect's body is the framework's meta-refresh page; `location` carries the answer.
        if ($response->isRedirection()) {
            return '';
        }

        $content = (string) $response->getContent();
        $type = (string) $response->headers->get('content-type');

        if (str_contains($type, 'json') && $content !== '') {
            return json_decode($content, flags: JSON_THROW_ON_ERROR);
        }

        return $content;
    }

    private function encode(mixed $value): string
    {
        return json_encode($value, JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE | JSON_PRESERVE_ZERO_FRACTION | JSON_THROW_ON_ERROR) . "\n";
    }
}
