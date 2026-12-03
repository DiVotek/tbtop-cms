<?php

declare(strict_types=1);

use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Hash;
use Tbtop\Cms\Tests\Fixtures\AdminUser;

uses(RefreshDatabase::class);

beforeEach(function (): void {
    config(['tbtop-cms.admin.model' => AdminUser::class]);
    config(['auth.providers.users.model' => AdminUser::class]);
    $this->artisan('cms:admin:create', ['email' => 'owner@example.com', '--password' => 'secret-password'])->assertExitCode(0);
});

function ownerPasswordIs(string $password): bool
{
    return Hash::check($password, (string) AdminUser::where('email', 'owner@example.com')->value('password'));
}

it('says an existing user keeps their password and names an ignored --password', function (): void {
    $this->artisan('cms:admin:create', ['email' => 'owner@example.com'])
        ->expectsOutputToContain('owner@example.com already exists: the password and the name are unchanged.')
        ->expectsOutputToContain('cms:admin:password owner@example.com')
        ->doesntExpectOutputToContain('Generated password')
        ->assertExitCode(0);
    $this->artisan('cms:admin:create', ['email' => 'owner@example.com', '--password' => 'another-password'])
        ->expectsOutputToContain('--password was ignored.')
        ->assertExitCode(0);

    expect(ownerPasswordIs('secret-password'))->toBeTrue();
});

it('sets the typed password and signs the user out of their sessions', function (): void {
    $this->withoutVite()->actingAs(AdminUser::where('email', 'owner@example.com')->firstOrFail(), 'web');
    $this->get('/admin/dashboard')->assertOk();

    $this->artisan('cms:admin:password', ['email' => 'owner@example.com'])
        ->expectsQuestion('New password (leave empty to generate one)', 'brand-new-password')
        ->doesntExpectOutputToContain('Generated password')
        ->expectsOutputToContain('Changed the password of owner@example.com')
        ->assertExitCode(0);

    expect(ownerPasswordIs('brand-new-password'))->toBeTrue();

    // The next request loads the user afresh, as a real one does.
    auth()->forgetGuards();
    $this->get('/admin/dashboard')->assertRedirect();
    expect(auth('web')->check())->toBeFalse();
});

it('generates a password when the answer is left empty', function (): void {
    $this->artisan('cms:admin:password', ['email' => 'owner@example.com'])
        ->expectsQuestion('New password (leave empty to generate one)', '')
        ->expectsOutputToContain('Generated password: ')
        ->assertExitCode(0);

    expect(ownerPasswordIs('secret-password'))->toBeFalse();
});

it('refuses a missing user and a short password', function (): void {
    $this->artisan('cms:admin:password', ['email' => 'nobody@example.com'])
        ->expectsOutputToContain('No user found for nobody@example.com.')
        ->assertExitCode(1);
    $this->artisan('cms:admin:password', ['email' => 'owner@example.com'])
        ->expectsQuestion('New password (leave empty to generate one)', 'short')
        ->expectsOutputToContain('The password must be at least 8 characters.')
        ->assertExitCode(1);

    expect(ownerPasswordIs('secret-password'))->toBeTrue();
});
