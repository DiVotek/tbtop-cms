<?php

declare(strict_types=1);

return [
    'shell' => 'Shell',
    'title' => 'Layouts',
    'subtitle' => 'The shell around every page and the layouts page types render in.',
    'shell_fields' => [
        'header' => 'Header',
        'footer' => 'Footer',
        'header_links' => 'Navigation',
        'footer_links' => 'Footer links',
        'link' => 'Link',
        'copyright' => 'Copyright line',
    ],
    'columns' => [
        'layout' => 'Layout',
        'description' => 'Description',
        'used_by' => 'Used by',
        'areas' => 'Block areas',
        'updated' => 'Updated',
    ],
    'used_by_all' => 'Every page',
    'areas_title' => 'Blocks',
    'blocks' => [
        'inactive_badge' => 'Off',
    ],
    'blocks_count' => ':count block|:count blocks',
    'updated_at' => 'Updated :time',
    'empty' => 'No blocks yet',
    'actions' => [
        'edit' => 'Edit',
        'save' => 'Save',
        'saved' => 'Layout saved',
    ],
    'edit_title' => 'Edit :slot layout',
];
