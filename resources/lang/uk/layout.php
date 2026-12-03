<?php

declare(strict_types=1);

return [
    'shell' => 'Оболонка',
    'title' => 'Макети',
    'subtitle' => 'Оболонка навколо кожної сторінки та макети, у яких рендеряться типи сторінок.',
    'shell_fields' => [
        'header' => 'Шапка',
        'footer' => 'Підвал',
        'header_links' => 'Навігація',
        'footer_links' => 'Посилання в підвалі',
        'link' => 'Посилання',
        'copyright' => 'Рядок копірайту',
    ],
    'columns' => [
        'layout' => 'Макет',
        'description' => 'Опис',
        'used_by' => 'Використовують',
        'areas' => 'Блокові зони',
        'updated' => 'Оновлено',
    ],
    'used_by_all' => 'Усі сторінки',
    'areas_title' => 'Блоки',
    'blocks' => [
        'inactive_badge' => 'Вимк.',
    ],
    'blocks_count' => ':count блок|:count блоки|:count блоків',
    'updated_at' => 'Оновлено :time',
    'empty' => 'Ще немає блоків',
    'actions' => [
        'edit' => 'Редагувати',
        'save' => 'Зберегти',
        'saved' => 'Макет збережено',
    ],
    'edit_title' => 'Редагування макета: :slot',
];
