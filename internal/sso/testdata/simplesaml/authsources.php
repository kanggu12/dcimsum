<?php

$config = [
    'admin' => ['core:AdminPassword'],
    'people' => [
        'exampleauth:UserPass',
        'users' => [
            'kim:kim-pw' => ['uid' => ['kim'], 'displayName' => ['Kim Lee'], 'mail' => ['kim@example.com'], 'groups' => ['dcim-admins', 'staff']],
            'sam:sam-pw' => ['uid' => ['sam'], 'displayName' => ['Sam Park'], 'mail' => ['sam@example.com'], 'groups' => ['sales']],
        ],
    ],
];
