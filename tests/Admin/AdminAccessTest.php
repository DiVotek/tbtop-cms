<?php

declare(strict_types=1);

use Illuminate\Foundation\Testing\RefreshDatabase;
use Tbtop\Cms\Tests\Fixtures\AdminUser;

uses(RefreshDatabase::class);

beforeEach(function (): void {
    config(['tbtop-cms.admin.model' => AdminUser::class]);
    config(['auth.providers.users.model' => AdminUser::class]);
});

it('redirects a guest to the login route from every admin section', function (string $path): void {
    $this->get($path)->assertRedirect(route('login'));
})->with([
    '/admin/dashboard',
    '/admin/pages',
    '/admin/pages/1/edit',
    '/admin/languages',
    '/admin/redirects',
    '/admin/form-submissions',
    '/admin/not-found',
    '/admin/layout',
    '/admin/blocks',
    '/admin/media-library',
    '/admin/users',
    '/admin/site-settings',
    '/admin/seo-settings',
    '/admin/notification-settings',
]);

it('forbids an authenticated user without a CMS profile', function (): void {
    $user = AdminUser::create(['name' => 'A', 'email' => 'no-profile@example.com', 'password' => 'secret']);

    $this->actingAs($user, 'web')->get('/admin/dashboard')->assertForbidden();
});
