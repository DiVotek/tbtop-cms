<?php

declare(strict_types=1);

use Tbtop\Admin\Dsl\S;
use Tbtop\Cms\Admin\Fields\BlockContent;
use Tbtop\Cms\Tests\Fixtures\RequiredFieldBlock;
use Tbtop\Cms\Tests\Fixtures\SimpleBlock;

beforeEach(function (): void {
    config(['tbtop-cms.blocks.types' => [SimpleBlock::class, RequiredFieldBlock::class]]);
});

/** @return array<string, string> kind => label */
function blockContentKindOptions(): array
{
    $node = json_decode(json_encode(BlockContent::make(app(S::class))), true);

    return array_column(findFieldByName($node, 'kind')['options']['options'] ?? [], 'label', 'value');
}

it('offers every registered kind in BlockContent::make()', function (): void {
    expect(array_keys(blockContentKindOptions()))->toBe(['Simple', 'RequiredField']);
});

it('labels each kind option in BlockContent::make() with the block label, not its raw kind', function (): void {
    expect(blockContentKindOptions()['RequiredField'] ?? null)->toBe('Needs a value');
});
