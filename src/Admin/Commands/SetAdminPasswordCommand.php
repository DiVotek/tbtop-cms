<?php

declare(strict_types=1);

namespace Tbtop\Cms\Admin\Commands;

use Illuminate\Console\Command;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Support\Facades\Hash;
use Illuminate\Support\Str;
use Tbtop\Cms\Admin\Commands\Concerns\InteractsWithAdminUsers;

/**
 * Sets a new password for an existing user: typed without echo, or generated
 * and printed once when left empty or when nobody can type (no terminal).
 * The admin panel's AuthenticateSession signs every session and remember
 * cookie carrying the old hash out. API tokens are not sessions and stay.
 */
class SetAdminPasswordCommand extends Command
{
    use InteractsWithAdminUsers;

    protected $signature = 'cms:admin:password {email}';

    protected $description = 'Set a new password for an existing user and sign them out everywhere.';

    public function handle(): int
    {
        $email = (string) $this->argument('email');
        $user = $this->findUser($email);

        if (! $user instanceof Model) {
            $this->error("No user found for {$email}.");

            return self::FAILURE;
        }

        $typed = (string) $this->secret('New password (leave empty to generate one)');

        if ($typed !== '' && strlen($typed) < 8) {
            $this->error('The password must be at least 8 characters.');

            return self::FAILURE;
        }

        $password = $typed !== '' ? $typed : Str::password();
        $user->forceFill(['password' => Hash::make($password)])->save();

        if ($typed === '') {
            $this->info("Generated password: {$password}");
        }

        $this->info("Changed the password of {$email} and signed them out of every session.");

        return self::SUCCESS;
    }
}
