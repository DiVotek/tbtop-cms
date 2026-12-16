<?php

declare(strict_types=1);

use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Mail;
use Tbtop\Cms\Admin\Models\CmsUserProfile;
use Tbtop\Cms\Cms;
use Tbtop\Cms\Language\Models\Language;
use Tbtop\Cms\Page\Enums\PageStatus;
use Tbtop\Cms\Page\Models\Page;
use Tbtop\Cms\Redirect\Models\Redirect;
use Tbtop\Cms\Settings\Settings;
use Tbtop\Cms\Tests\Fixtures\ApiUser;
use Tbtop\Cms\Tests\Golden\GoldenRecorder;

/*
 * Golden scenario `blog`: a home page with a contact form, a blog category
 * with published, draft and scheduled articles, a redirect, en + uk. Captures
 * the pages, 404s, the redirect, sitemap/robots/llms.txt, markdown, a form
 * submission and the pages API. UPDATE_GOLDEN=1 rewrites
 * tests/Golden/fixtures/blog.
 */

uses(RefreshDatabase::class);

/** Bearer value of the scenario's API token: Sanctum stores sha256 of the part after `|`. */
const GOLDEN_TOKEN = '1|golden-token';

/** @param  array<string, string>  $text  locale => paragraph */
function goldenRichtext(array $text): array
{
    return array_map(static fn (string $line): array => ['root' => ['type' => 'root', 'children' => [
        ['type' => 'paragraph', 'children' => [['type' => 'text', 'text' => $line, 'format' => 0]]],
    ]]], $text);
}

function seedGoldenBlog(string $now): void
{
    $settings = app(Settings::class);
    $settings->set('site.name', 'Acme');
    $settings->set('seo.markdown.enabled', true);
    $settings->set('seo.llms_txt.enabled', true);

    Language::factory()->default()->create(['locale' => 'en', 'name' => 'English']);
    Language::factory()->create(['locale' => 'uk', 'name' => 'Українська', 'sort_order' => 1]);

    $live = ['status' => PageStatus::Published, 'published_at' => '2026-01-10 09:00:00'];
    Page::forceCreate([...$live, 'id' => 1, 'type' => 'page', 'is_system' => true, 'system_key' => 'home',
        'name' => ['en' => 'Home', 'uk' => 'Головна'], 'heading' => ['en' => 'Welcome', 'uk' => 'Вітаємо'],
        'content' => [
            ['id' => '01JGOLDEN00000000000HERO02', 'kind' => 'Hero', 'active' => true, 'data' => ['title' => ['en' => 'Acme blog', 'uk' => 'Блог Акме']]],
            ['id' => '01JGOLDEN00000000000FORM01', 'kind' => 'ContactForm', 'active' => true, 'data' => ['heading' => ['en' => 'Write to us', 'uk' => 'Напишіть нам'], 'recipient' => 'ops@example.test']],
        ],
    ]);
    Page::forceCreate([...$live, 'id' => 10, 'type' => 'category', 'name' => ['en' => 'Blog', 'uk' => 'Блог'],
        'summary' => ['en' => 'Notes from the team', 'uk' => 'Нотатки команди']]);
    Page::forceCreate([...$live, 'id' => 11, 'type' => 'article', 'parent_id' => 10, 'name' => ['en' => 'First post', 'uk' => 'Перший допис'],
        'summary' => ['en' => 'How we started', 'uk' => 'Як ми почали'], 'body' => goldenRichtext(['en' => 'It began in a garage.', 'uk' => 'Усе почалося в гаражі.']),
        'seo' => ['title' => ['en' => 'Our first post'], 'description' => ['en' => 'The story of how Acme started']]]);
    Page::forceCreate([...$live, 'id' => 12, 'type' => 'article', 'parent_id' => 10, 'published_at' => '2026-01-12 09:00:00',
        'name' => ['en' => 'Second post', 'uk' => 'Другий допис'], 'is_indexable' => false]);
    Page::forceCreate(['id' => 13, 'type' => 'article', 'parent_id' => 10, 'status' => PageStatus::Draft, 'name' => ['en' => 'Draft post']]);
    Page::forceCreate([...$live, 'id' => 14, 'type' => 'article', 'parent_id' => 10, 'published_at' => '2026-02-01 09:00:00', 'name' => ['en' => 'Future post']]);

    Redirect::query()->forceCreate(['from_path' => 'old-blog', 'to_path' => 'blog', 'locale' => 'en', 'status_code' => 301]);

    $user = ApiUser::query()->forceCreate(['id' => 1, 'name' => 'Publisher', 'email' => 'social@example.com', 'password' => 'secret']);
    DB::table('users')->update(['password' => 'not-a-real-hash']);
    CmsUserProfile::query()->forceCreate(['user_id' => $user->id]);
    issueApiToken(10);
    DB::table('personal_access_tokens')->update(['id' => 1, 'token' => hash('sha256', 'golden-token')]);
}

it('matches the blog golden fixtures', function (): void {
    $now = '2026-01-15T10:00:00+00:00';
    $this->travelTo($now);
    Mail::fake();
    seedGoldenBlog($now);
    app(Cms::class)->frontendRoutes();

    $golden = new GoldenRecorder('blog');
    $golden->input($now, ['users', 'personal_access_tokens']);

    $inertia = ['X-Inertia' => 'true'];
    $get = function (string $case, string $uri, array $headers = []) use ($golden): void {
        $golden->capture($case, 'GET', $uri, $headers, null, $this->get($uri, $headers));
    };

    $get('home-en', '/', $inertia);
    $get('home-uk', '/uk', $inertia);
    $get('category-en', '/blog', $inertia);
    $get('article-en', '/blog/first-post', $inertia);
    $get('article-uk', '/uk/bloh/pershyy-dopys', $inertia);
    $get('article-noindex-en', '/blog/second-post', $inertia);
    $get('draft-404', '/blog/draft-post', $inertia);
    $get('scheduled-404', '/blog/future-post', $inertia);
    $get('missing-404', '/nothing-here', $inertia);
    $get('redirect', '/old-blog');
    $get('article-en-md', '/blog/first-post.md');
    $get('article-en-accept-md', '/blog/first-post', ['Accept' => 'text/markdown']);
    $get('home-md', '/index.md');
    $get('sitemap', '/sitemap.xml');
    $get('sitemap-1', '/sitemap-1.xml');
    $get('robots', '/robots.txt');
    $get('llms', '/llms.txt');

    $submit = '/_cms/forms/en/1/01JGOLDEN00000000000FORM01';
    $form = ['name' => 'Ada', 'email' => 'ada@example.test', 'message' => 'Hello there'];
    $golden->capture('form-submit', 'POST', $submit, [], $form, $this->post($submit, $form), ['tbtop_form_submissions']);
    $bad = ['name' => '', 'email' => 'not-an-email'];
    $golden->capture('form-invalid', 'POST', $submit, ['Accept' => 'application/json'], $bad, $this->postJson($submit, $bad));

    $api = ['Authorization' => 'Bearer ' . GOLDEN_TOKEN, 'Accept' => 'application/json'];
    foreach ([
        'api-token' => '/api/cms/v1/token',
        'api-pages' => '/api/cms/v1/pages',
        'api-page' => '/api/cms/v1/pages/11',
        'api-locales' => '/api/cms/v1/locales',
        'api-type-fields' => '/api/cms/v1/types/article/fields',
    ] as $case => $uri) {
        $golden->capture($case, 'GET', $uri, $api, null, $this->getJson($uri, $api));
    }
    $create = ['parent_id' => 10, 'translations' => ['en' => ['name' => 'Third post', 'summary' => 'Fresh'], 'uk' => ['name' => 'Третій допис']]];
    $golden->capture('api-create', 'POST', '/api/cms/v1/pages', $api, $create, $this->postJson('/api/cms/v1/pages', $create, $api), ['tbtop_pages', 'tbtop_page_slugs']);

    expect($golden->finish())->toBe([], 'Stale golden fixtures: rerun with UPDATE_GOLDEN=1 and review the diff.');
})->skip(runsOnMySql(), 'Golden fixtures are captured on SQLite.');
