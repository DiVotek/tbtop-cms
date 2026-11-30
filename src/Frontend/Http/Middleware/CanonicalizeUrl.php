<?php

declare(strict_types=1);

namespace Tbtop\Cms\Frontend\Http\Middleware;

use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\RedirectResponse;
use Symfony\Component\HttpFoundation\Response;

/**
 * 301s `/index.php…` and trailing-slash spellings of a frontend URL, which Laravel serves as duplicate 200s.
 * Reads raw REQUEST_URI: behind nginx `/index.php` arrives as base URL with path info `/`.
 * Root-relative Location: an untrusted TLS proxy makes the request look like http, so an absolute URL adds an extra hop.
 */
class CanonicalizeUrl
{
    private const string FRONT_CONTROLLER = '/index.php';

    public function handle(Request $request, Closure $next): Response
    {
        if (! $request->isMethod('GET') && ! $request->isMethod('HEAD')) {
            return $next($request);
        }

        $requestUri = $request->server->getString('REQUEST_URI');
        $queryStart = strpos($requestUri, '?');
        $path = $queryStart === false ? $requestUri : substr($requestUri, 0, $queryStart);
        $query = $queryStart === false ? '' : substr($requestUri, $queryStart);

        $canonical = $this->canonicalPath($path);

        if ($canonical === $path) {
            return $next($request);
        }

        return new RedirectResponse($canonical . $query, Response::HTTP_MOVED_PERMANENTLY);
    }

    private function canonicalPath(string $path): string
    {
        if ($path === self::FRONT_CONTROLLER || str_starts_with($path, self::FRONT_CONTROLLER . '/')) {
            $path = substr($path, strlen(self::FRONT_CONTROLLER));
        }

        // One leading slash only: `//host` or `/\host` in a Location is another site to a browser.
        return '/' . trim($path, '/\\');
    }
}
