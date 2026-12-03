<?php

declare(strict_types=1);

namespace Tbtop\Cms\Page\System\BuiltIn;

use Tbtop\Cms\Page\Enums\ErrorClass;
use Tbtop\Cms\Page\System\SystemPage;

/**
 * The page rendered for every status of one class: never served at a URL,
 * never indexed, found by error_class (ErrorPageResolver).
 */
abstract class ErrorPage extends SystemPage
{
    abstract public function errorClass(): ErrorClass;

    public function key(): string
    {
        return 'error_' . $this->errorClass()->value;
    }

    public function name(): string
    {
        $class = $this->errorClass()->value;

        return (string) config("tbtop-cms.pages.errors.{$class}.name", $class);
    }

    public function heading(): string
    {
        return (string) __("tbtop-cms::errors.{$this->errorClass()->value}.heading");
    }

    #[\Override]
    public function isIndexable(): bool
    {
        return false;
    }

    #[\Override]
    public function hasUrl(): bool
    {
        return false;
    }
}
