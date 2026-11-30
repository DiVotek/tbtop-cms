<?php

declare(strict_types=1);

namespace Tbtop\Cms\Frontend\Http\Middleware;

use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

/**
 * Adds `tbtop-cms.frontend.security_headers` to frontend responses; a null or empty value turns that header off.
 */
class SecurityHeaders
{
    /**
     * HSTS omits includeSubDomains: one http-only subdomain would be unreachable for a year.
     * CSP ships report-only: a policy is watched on a real site before it enforces.
     * Read from code too: a host config that publishes `frontend` would otherwise lose them.
     */
    public const array DEFAULTS = [
        'Strict-Transport-Security' => 'max-age=31536000',
        'Referrer-Policy' => 'strict-origin-when-cross-origin',
        'Permissions-Policy' => 'camera=(), microphone=(), geolocation=(), payment=(), usb=()',
        'Content-Security-Policy-Report-Only' => "default-src 'self'; "
            . "script-src 'self' 'unsafe-inline' https://www.googletagmanager.com https://*.google-analytics.com; "
            . "style-src 'self' 'unsafe-inline'; "
            . "img-src 'self' data: blob: https:; "
            . "font-src 'self' data:; "
            . "connect-src 'self' https://*.google-analytics.com https://*.analytics.google.com https://*.googletagmanager.com; "
            . "frame-src 'self' https://www.googletagmanager.com; "
            . "frame-ancestors 'self'; base-uri 'self'; form-action 'self'; object-src 'none'",
    ];

    public function handle(Request $request, Closure $next): Response
    {
        $response = $next($request);

        foreach ($this->configured() as $name => $value) {
            $response->headers->set($name, $value);
        }

        return $response;
    }

    /** @return array<string, string> */
    private function configured(): array
    {
        $headers = config('tbtop-cms.frontend.security_headers', self::DEFAULTS);

        if (! is_array($headers)) {
            return [];
        }

        $valid = [];

        foreach ($headers as $name => $value) {
            if (is_string($name) && is_string($value) && trim($value) !== '') {
                $valid[$name] = $value;
            }
        }

        return $valid;
    }
}
