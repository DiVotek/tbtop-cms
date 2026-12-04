<?php

declare(strict_types=1);

use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Str;
use Symfony\Component\Uid\Ulid;
use Tbtop\Cms\Cms;
use Tbtop\Cms\Language\Models\Language;
use Tbtop\Cms\Layout\Models\Layout;
use Tbtop\Cms\Page\System\SystemPages;
use Tbtop\Cms\Settings\Settings;
use Tbtop\Cms\Tests\Golden\GoldenRecorder;
use Tbtop\Cms\Tests\Golden\Host\CartPage;
use Tbtop\Cms\Tests\Golden\Host\SearchPage;

/*
 * Golden scenario `system-pages`: the host declares two system pages
 * (`search` with its own slug, blocks and Layout; `cart` of the host type
 * `landing`, slug from its name, not indexable) beside the built-ins.
 * Case `install` runs cms:system-pages on input.json and pins the rows it
 * creates (block ids are generated: a port compares them as aliases); the
 * reads after it see those rows. UPDATE_GOLDEN=1 rewrites
 * tests/Golden/fixtures/system-pages.
 */

uses(RefreshDatabase::class);

it('matches the system-pages golden fixtures', function (): void {
    $now = '2026-01-15T10:00:00+00:00';
    $this->travelTo($now);

    config()->set('tbtop-cms.pages.system', [SearchPage::class, CartPage::class]);
    app()->forgetInstance(SystemPages::class);

    // Stable ids for the blocks sync generates, so the fixture is reproducible.
    $ulids = 0;
    Str::createUlidsUsing(static function () use (&$ulids): Ulid {
        return new Ulid(sprintf('01JGSYS%019d', ++$ulids));
    });

    app(Settings::class)->set('site.name', 'Acme');
    app(Settings::class)->set('seo.markdown.enabled', true);

    Language::factory()->default()->create(['locale' => 'en', 'name' => 'English']);
    Language::factory()->create(['locale' => 'uk', 'name' => 'Українська', 'sort_order' => 1]);

    Layout::query()->create(['slot' => 'promo', 'data' => ['tagline' => ['en' => 'Built to last', 'uk' => 'Створено надовго']]]);

    $golden = new GoldenRecorder('system-pages');
    $golden->input($now);

    $exit = Artisan::call('cms:system-pages');
    $golden->command('install', 'cms:system-pages', $exit, ['tbtop_pages', 'tbtop_page_slugs']);

    app(Cms::class)->frontendRoutes();

    $headers = ['X-Inertia' => 'true'];
    foreach (['search-en' => '/find', 'search-uk' => '/uk/search', 'cart-en' => '/shopping-cart', 'home-en' => '/'] as $case => $uri) {
        $golden->capture($case, 'GET', $uri, $headers, null, $this->get($uri, $headers));
    }
    $golden->capture('search-md', 'GET', '/find.md', [], null, $this->get('/find.md'));

    Str::createUlidsNormally();

    expect($golden->finish())->toBe([], 'Stale golden fixtures: rerun with UPDATE_GOLDEN=1 and review the diff.');
})->skip(runsOnMySql(), 'Golden fixtures are captured on SQLite.');
