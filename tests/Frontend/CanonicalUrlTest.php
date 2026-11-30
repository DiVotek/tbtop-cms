<?php

declare(strict_types=1);

use Illuminate\Contracts\Http\Kernel;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Http\Request;
use Illuminate\Testing\TestResponse;
use Tbtop\Cms\Cms;
use Tbtop\Cms\Language\Models\Language;
use Tbtop\Cms\Page\Enums\PageStatus;
use Tbtop\Cms\Page\Models\Page;

uses(RefreshDatabase::class);

// The test client trims a trailing slash and Request::create() rejects a backslash, while a real server passes
// both through in REQUEST_URI: set it raw and let the kernel route it.
/** @param array<string, string> $server */
function canonicalUrlRequest(string $uri, string $method = 'GET', array $server = []): TestResponse
{
    $request = Request::create('http://localhost/', $method, server: $server);
    $request->server->set('REQUEST_URI', $uri);

    return TestResponse::fromBaseResponse(app(Kernel::class)->handle($request));
}

beforeEach(function (): void {
    Language::factory()->default()->create(['locale' => 'en']);
    app(Cms::class)->frontendRoutes();
});

it('sends a duplicate spelling of a page URL to the canonical one in a single 301', function (string $requested, string $canonical): void {
    canonicalUrlRequest($requested)->assertStatus(301)->assertHeader('Location', $canonical)->assertHeader('Strict-Transport-Security');
})->with([
    'front controller' => ['/index.php', '/'],
    'front controller with query' => ['/index.php?utm=a', '/?utm=a'],
    'front controller prefix' => ['/index.php/about?x=1', '/about?x=1'],
    'trailing slash' => ['/about/', '/about'],
    'trailing slash keeps the raw query' => ['/about/?b=2&a=1', '/about?b=2&a=1'],
    'locale home with trailing slash' => ['/uk/', '/uk'],
    'repeated slashes' => ['/about//', '/about'],
    'leading double slash stays on this host' => ['//evil.example/', '/evil.example'],
    'leading backslash stays on this host' => ['/\\evil.example/', '/evil.example'],
    'front controller then double slash stays on this host' => ['/index.php//evil.example/', '/evil.example'],
]);

it('sees the front controller that nginx hands over as base URL, not path info', function (): void {
    canonicalUrlRequest('/index.php/about', server: ['SCRIPT_NAME' => '/index.php', 'SCRIPT_FILENAME' => '/srv/public/index.php'])
        ->assertStatus(301)
        ->assertHeader('Location', '/about');
});

it('serves a canonical page URL without redirecting', function (): void {
    Page::factory()->create(['status' => PageStatus::Published, 'name' => ['en' => 'About']]);

    $this->get('/about', ['X-Inertia' => 'true'])->assertOk();
});

it('leaves the site root alone', function (): void {
    expect(canonicalUrlRequest('/')->status())->not->toBe(301);
});

it('does not redirect a POST, which would drop its body', function (): void {
    expect(canonicalUrlRequest('/_cms/forms/en/1/missing/', 'POST')->status())->not->toBe(301);
});
