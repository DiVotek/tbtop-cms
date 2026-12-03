<?php

declare(strict_types=1);

use Illuminate\Foundation\Testing\RefreshDatabase;
use Tbtop\Cms\Cms;
use Tbtop\Cms\Language\Models\Language;
use Tbtop\Cms\Layout\Models\Layout;
use Tbtop\Cms\Page\Enums\PageStatus;
use Tbtop\Cms\Page\Models\Page;
use Tbtop\Cms\Settings\Settings;
use Tbtop\Cms\Tests\Golden\GoldenRecorder;

/*
 * Golden scenario `landing` (Rust spike slice): one published page of a type
 * that names a Layout, in two locales, with Hero and FAQ blocks, an inactive
 * block and an unknown kind; the Layout's text and blocks fields and the
 * default Shell's copyright filled. Captures the full Inertia page per
 * locale and its markdown. UPDATE_GOLDEN=1 rewrites tests/Golden/fixtures/landing.
 */

uses(RefreshDatabase::class);

it('matches the landing golden fixtures', function (): void {
    $now = '2026-01-15T10:00:00+00:00';
    $this->travelTo($now);

    app(Settings::class)->set('site.name', 'Acme');
    app(Settings::class)->set('seo.markdown.enabled', true);

    Language::factory()->default()->create(['locale' => 'en', 'name' => 'English']);
    Language::factory()->create(['locale' => 'uk', 'name' => 'Українська', 'sort_order' => 1]);

    Layout::query()->create(['slot' => 'shell', 'data' => ['copyright' => ['en' => '© 2026 Acme', 'uk' => '© 2026 Акме']]]);
    Layout::query()->create(['slot' => 'promo', 'data' => ['tagline' => ['en' => 'Built to last', 'uk' => 'Створено надовго']]]);
    Layout::query()->create(['slot' => 'promo.banner', 'content' => [[
        'id' => '01JGOLDEN0000000000BANNER1',
        'kind' => 'Hero',
        'active' => true,
        'data' => ['title' => ['en' => 'Spring sale', 'uk' => 'Весняний розпродаж'], 'ctaLabel' => ['en' => 'Shop', 'uk' => 'До крамниці'], 'ctaHref' => '/shop'],
    ]]]);

    $page = Page::forceCreate([
        'id' => 1,
        'type' => 'landing',
        'status' => PageStatus::Published,
        'published_at' => $now,
        'name' => ['en' => 'About us', 'uk' => 'Про нас'],
        'title' => ['en' => 'About us', 'uk' => 'Про нас'],
        'summary' => ['en' => 'Who we are', 'uk' => 'Хто ми'],
        'content' => [
            [
                'id' => '01JGOLDEN00000000000HERO01',
                'kind' => 'Hero',
                'active' => true,
                'data' => [
                    'title' => ['en' => 'We build sites', 'uk' => 'Ми робимо сайти'],
                    'subtitle' => ['en' => 'Fast and simple', 'uk' => 'Швидко і просто'],
                    'ctaLabel' => ['en' => 'Contact us', 'uk' => 'Напишіть нам'],
                    'ctaHref' => 'https://example.com/contact',
                ],
            ],
            [
                'id' => '01JGOLDEN000000000000FAQ01',
                'kind' => 'faq',
                'active' => true,
                'data' => [
                    'heading' => ['en' => 'Questions', 'uk' => 'Питання'],
                    'items' => [
                        ['question' => ['en' => 'How long?', 'uk' => 'Скільки часу?'], 'answer' => ['en' => 'Two weeks.', 'uk' => 'Два тижні.']],
                        ['question' => ['en' => '', 'uk' => ''], 'answer' => ['en' => '', 'uk' => '']],
                        ['question' => ['en' => 'How much?', 'uk' => 'Скільки коштує?'], 'answer' => ['en' => 'It depends.', 'uk' => 'Залежить.']],
                    ],
                ],
            ],
            [
                'id' => '01JGOLDEN0000000000HIDDEN1',
                'kind' => 'Hero',
                'active' => false,
                'data' => ['title' => ['en' => 'Hidden', 'uk' => 'Приховано']],
            ],
            [
                'id' => '01JGOLDEN00000000UNKNOWN01',
                'kind' => 'Gallery',
                'active' => true,
                'data' => ['images' => []],
            ],
        ],
    ]);

    app(Cms::class)->frontendRoutes();

    $golden = new GoldenRecorder('landing');
    $golden->input($now);

    $page->refresh();
    foreach (['en' => '/' . $page->pathFor('en'), 'uk' => '/uk/' . $page->pathFor('uk')] as $locale => $uri) {
        $headers = ['X-Inertia' => 'true'];
        $golden->capture("page-{$locale}", 'GET', $uri, $headers, null, $this->get($uri, $headers));
        $golden->capture("page-{$locale}-md", 'GET', "{$uri}.md", [], null, $this->get("{$uri}.md"));
    }

    expect($golden->finish())->toBe([], 'Stale golden fixtures: rerun with UPDATE_GOLDEN=1 and review the diff.');
})->skip(runsOnMySql(), 'Golden fixtures are captured on SQLite.');
