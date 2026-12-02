<?php

declare(strict_types=1);

namespace Tbtop\Cms\Tests\Golden;

use Tbtop\Cms\Block\Blocks\ContactForm;
use Tbtop\Cms\Block\Blocks\HeroBlock;
use Tbtop\Cms\Layout\BuiltIn\DefaultShell;
use Tbtop\Cms\Tests\Fixtures\ApiTestCase;
use Tbtop\Cms\Tests\Golden\Host\LandingType;
use Workbench\App\Blocks\FaqBlock;

/**
 * The golden host: the pages API on, the stock blocks plus the workbench FAQ,
 * the default Shell, and the host classes under tests/Golden/Host. Everything
 * a port must reproduce is listed in tests/Golden/fixtures/README.md.
 */
class GoldenTestCase extends ApiTestCase
{
    protected function defineEnvironment($app): void
    {
        parent::defineEnvironment($app);

        $config = $app['config'];
        $config->set('app.key', 'base64:' . base64_encode(str_repeat('g', 32)));
        $config->set('app.url', 'http://localhost');
        $config->set('cache.default', 'array');
        $config->set('tbtop-cms.layout.shell', DefaultShell::class);
        $config->set('tbtop-cms.blocks.types', [HeroBlock::class, ContactForm::class, FaqBlock::class]);
        $config->set('tbtop-cms.pages.types', [LandingType::class]);
    }
}
