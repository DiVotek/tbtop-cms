<?php

declare(strict_types=1);

use Illuminate\Foundation\Testing\RefreshDatabase;
use Tbtop\Cms\Cms;
use Tbtop\Cms\Language\Models\Language;
use Tbtop\Cms\Page\Enums\PageStatus;
use Tbtop\Cms\Page\Models\Page;
use Tbtop\Cms\Settings\Settings;
use Tbtop\Cms\Tests\Golden\GoldenRecorder;

/*
 * Golden scenario `closed`: the site-wide indexing switch is off
 * (`seo.indexing_enabled` = false) while markdown twins and llms.txt are on.
 * Captures a page (noindex), robots, sitemap, llms.txt and a markdown twin.
 * UPDATE_GOLDEN=1 rewrites tests/Golden/fixtures/closed.
 */

uses(RefreshDatabase::class);

it('matches the closed-site golden fixtures', function (): void {
    $now = '2026-01-15T10:00:00+00:00';
    $this->travelTo($now);

    $settings = app(Settings::class);
    $settings->set('site.name', 'Acme');
    $settings->set('seo.indexing_enabled', false);
    $settings->set('seo.markdown.enabled', true);
    $settings->set('seo.llms_txt.enabled', true);

    Language::factory()->default()->create(['locale' => 'en', 'name' => 'English']);

    Page::forceCreate(['id' => 1, 'type' => 'page', 'is_system' => true, 'system_key' => 'home',
        'status' => PageStatus::Published, 'published_at' => '2026-01-10 09:00:00',
        'name' => ['en' => 'Home'], 'heading' => ['en' => 'Welcome'],
        'content' => [['id' => '01JGOLDEN00000000000HERO03', 'kind' => 'Hero', 'active' => true, 'data' => ['title' => ['en' => 'Acme']]]],
    ]);
    Page::forceCreate(['id' => 2, 'type' => 'page', 'status' => PageStatus::Published, 'published_at' => '2026-01-10 09:00:00',
        'name' => ['en' => 'About'], 'summary' => ['en' => 'Who we are']]);

    app(Cms::class)->frontendRoutes();

    $golden = new GoldenRecorder('closed');
    $golden->input($now);

    $get = function (string $case, string $uri, array $headers = []) use ($golden): void {
        $golden->capture($case, 'GET', $uri, $headers, null, $this->get($uri, $headers));
    };
    // A file the closed site no longer serves is a 404 page; X-Inertia keeps it a JSON page object.
    $inertia = ['X-Inertia' => 'true'];
    $get('home', '/', $inertia);
    $get('about', '/about', $inertia);
    $get('about-md', '/about.md', $inertia);
    $get('robots', '/robots.txt');
    $get('sitemap', '/sitemap.xml', $inertia);
    $get('llms', '/llms.txt', $inertia);

    expect($golden->finish())->toBe([], 'Stale golden fixtures: rerun with UPDATE_GOLDEN=1 and review the diff.');
})->skip(runsOnMySql(), 'Golden fixtures are captured on SQLite.');
