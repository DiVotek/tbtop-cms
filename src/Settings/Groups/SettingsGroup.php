<?php

declare(strict_types=1);

namespace Tbtop\Cms\Settings\Groups;

use Tbtop\Admin\Dsl\Fields\Field;
use Tbtop\Admin\Dsl\Fields\Password;
use Tbtop\Admin\Dsl\Node;
use Tbtop\Admin\Dsl\RecordDefaults;
use Tbtop\Admin\Dsl\S;
use Tbtop\Admin\Dsl\TextBlock;
use Tbtop\Cms\Block\ResolveContext;
use Tbtop\Cms\Block\Support\FormResolver;
use Tbtop\Cms\Settings\Settings;

/**
 * A set of site settings declared in code, with its own admin page under
 * Settings. Each field is stored as `{key}.{field}` in the settings store.
 * The form is the same DSL as Block::form(): `->default()` is the value
 * until an editor saves one, `->translatable()` stores one per locale, and
 * `$s->password('x')->secret()` is stored encrypted and never reaches the
 * browser or the site.
 *
 * Register a class in `tbtop-cms.settings.groups`; resolve it from the
 * container to read it (`app(ShopSettings::class)->value('currency')`).
 */
abstract class SettingsGroup
{
    /** @var array<string, Field>|null */
    private ?array $fieldMap = null;

    /** Store prefix and admin URL segment. Stored: renaming it loses the saved values. */
    abstract public function key(): string;

    abstract public function label(): string;

    /**
     * Fields may sit inside tabs, grids and sections; a repeater is one
     * field. Field names may not contain dots.
     *
     * @return list<Field|Node|TextBlock>
     */
    abstract public function fields(S $s): array;

    /** Whether the site gets resolve()'s output as `cms.settings.{key}`. Secrets never do. */
    public function isPublic(): bool
    {
        return false;
    }

    public function description(): ?string
    {
        return null;
    }

    /** Position in the admin's Settings menu, after the built-in pages. */
    public function order(): int
    {
        return 100;
    }

    /**
     * What the site gets, from the stored values flattened to the locale
     * (secrets left out). Like Block::resolve(): every field by its kind
     * unless overridden.
     *
     * @param  array<string, mixed>  $input
     * @return array<string, mixed>
     */
    public function resolve(array $input, ResolveContext $ctx): array
    {
        return (new FormResolver)->resolve($this->dataFields(), $input, $ctx);
    }

    /**
     * Runs on the submitted values before anything is stored: normalize
     * them, or throw a ValidationException to reject the save. A field
     * missing from the result is left as stored.
     *
     * @param  array<string, mixed>  $input
     * @return array<string, mixed>
     */
    public function beforeSave(array $input): array
    {
        return $input;
    }

    /**
     * Runs after the values are stored, for side effects outside the
     * settings store.
     *
     * @param  array<string, mixed>  $input
     */
    public function saved(array $input): void {}

    /** The stored value of a field, else its ->default(). Raw: a locale map for a translatable field, a media id for media. */
    final public function value(string $field): mixed
    {
        $definition = $this->field($field);

        return app(Settings::class)->get($this->storeKey($field), $definition->defaultValue());
    }

    /**
     * Every field's value() except secrets.
     *
     * @return array<string, mixed>
     */
    final public function values(): array
    {
        $values = [];
        foreach ($this->fieldMap() as $name => $field) {
            if (! self::isSecretField($field)) {
                $values[$name] = $this->value($name);
            }
        }

        return $values;
    }

    final public function storeKey(string $field): string
    {
        return $this->key() . '.' . $field;
    }

    /** @return array<string, Field> top-level data fields by name, layout containers looked through */
    final public function fieldMap(): array
    {
        if ($this->fieldMap !== null) {
            return $this->fieldMap;
        }

        $map = [];
        foreach (RecordDefaults::topLevelFields($this->fields(new S)) as $field) {
            if (str_contains($field->name, '.')) {
                throw new \InvalidArgumentException("Settings group [{$this->key()}] field \"{$field->name}\" may not contain a dot.");
            }
            $map[$field->name] = $field;
        }

        return $this->fieldMap = $map;
    }

    /** @return list<string> */
    final public function secretFields(): array
    {
        return array_keys(array_filter($this->fieldMap(), self::isSecretField(...)));
    }

    /** @return list<Field> */
    private function dataFields(): array
    {
        return array_values(array_filter($this->fieldMap(), static fn (Field $field): bool => ! self::isSecretField($field)));
    }

    private function field(string $name): Field
    {
        return $this->fieldMap()[$name]
            ?? throw new \InvalidArgumentException("Settings group [{$this->key()}] has no field [{$name}].");
    }

    private static function isSecretField(Field $field): bool
    {
        return $field instanceof Password && $field->isSecret();
    }
}
