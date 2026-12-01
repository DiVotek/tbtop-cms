<?php

declare(strict_types=1);

namespace Tbtop\Cms\Page\System\BuiltIn;

use Tbtop\Cms\Page\Enums\ErrorClass;

class ClientError extends ErrorPage
{
    public function errorClass(): ErrorClass
    {
        return ErrorClass::ClientError;
    }
}
