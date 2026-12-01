<?php

declare(strict_types=1);

namespace Tbtop\Cms\Page\System;

use Tbtop\Cms\Layout\Layout;

/**
 * A page the site cannot work without (home, cart, checkout): declared in
 * code, created by `cms:system-pages`, found by key instead of by an id or
 * slug that differs between installs. The row is an ordinary page of
 * type(): editors edit its content, name and slug, but cannot delete it or
 * change its type or status.
 *
 * Register a class in `tbtop-cms.pages.system`. The built-in Home,
 * ClientError and ServerError are always registered; a listed class that
 * extends one takes its place (`vendor:publish --tag=tbtop-cms-system-pages`).
 */
abstract class SystemPage
{
    /**
     * The Layout this page renders in, over its type's: a cart's logic lives
     * in its own Layout without a page type of its own. Not stored, so it may
     * change at any time, unlike type().
     *
     * @var class-string<Layout>|null
     */
    protected ?string $layout = null;

    /**
     * The handle the site finds the page by — `Cms::systemPage('cart')`,
     * `cms.systemPages.cart`. Stored on the row, so renaming it later
     * orphans the existing page and creates a new one.
     */
    abstract public function key(): string;

    /** Name (and title) the page is created with, in the default locale. */
    abstract public function name(): string;

    /** Must be a registered page type that needs no parent. */
    public function type(): string
    {
        return 'page';
    }

    /** Slug the page is created with; null derives it from name(). */
    public function slug(): ?string
    {
        return null;
    }

    /**
     * Blocks the page is created with, in the Page::$content envelope; ids,
     * sort, active and data may be left out. Null starts from the type's
     * template().
     *
     * @return list<array<string, mixed>>|null
     */
    public function content(): ?array
    {
        return null;
    }

    /** @return class-string<Layout>|null */
    public function layout(): ?string
    {
        return $this->layout;
    }

    public function isIndexable(): bool
    {
        return true;
    }

    /**
     * Whether the site gets the page's URL in `cms.systemPages`. False for
     * pages that are not served at a URL (the error pages).
     */
    public function hasUrl(): bool
    {
        return true;
    }
}
