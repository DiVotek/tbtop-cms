<?php

declare(strict_types=1);

use Illuminate\Foundation\Testing\RefreshDatabase;
use Tbtop\Cms\Cms;
use Tbtop\Cms\Language\Models\Language;
use Tbtop\Cms\Page\Enums\PageStatus;
use Tbtop\Cms\Page\Models\Page;

uses(RefreshDatabase::class);

beforeEach(function (): void {
    Language::factory()->default()->create(['locale' => 'en']);
    Page::factory()->create(['status' => PageStatus::Published, 'name' => ['en' => 'About']]);
});

it('sends the security headers on a page', function (): void {
    app(Cms::class)->frontendRoutes();

    $this->get('/about', ['X-Inertia' => 'true'])
        ->assertOk()
        ->assertHeader('Strict-Transport-Security', 'max-age=31536000')
        ->assertHeader('Referrer-Policy', 'strict-origin-when-cross-origin')
        ->assertHeader('Permissions-Policy')
        ->assertHeader('Content-Security-Policy-Report-Only')
        ->assertHeaderMissing('Content-Security-Policy');
});

it('keeps sending them when a host config publishes frontend without the key', function (): void {
    config()->set('tbtop-cms.frontend', ['middleware' => []]);
    app(Cms::class)->frontendRoutes();

    $this->get('/about', ['X-Inertia' => 'true'])->assertHeader('Strict-Transport-Security', 'max-age=31536000');
});

it('drops a header the host sets to null and sends a host value as given', function (): void {
    config()->set('tbtop-cms.frontend.security_headers', [
        'Strict-Transport-Security' => null,
        'Referrer-Policy' => 'no-referrer',
    ]);
    app(Cms::class)->frontendRoutes();

    $this->get('/about', ['X-Inertia' => 'true'])
        ->assertHeaderMissing('Strict-Transport-Security')
        ->assertHeader('Referrer-Policy', 'no-referrer');
});
