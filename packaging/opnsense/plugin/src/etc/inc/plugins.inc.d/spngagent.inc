<?php

/*
 * Smokeping-ng agent: entry in the list of services and start with the firewall.
 * SPDX-License-Identifier: AGPL-3.0-only
 */

function spngagent_enabled()
{
    global $config;

    return isset($config['OPNsense']['SpngAgent']['general']['enabled'])
        && $config['OPNsense']['SpngAgent']['general']['enabled'] == '1';
}

function spngagent_configure()
{
    return [
        'bootup' => ['spngagent_configure_bootup'],
    ];
}

function spngagent_configure_bootup($verbose = false)
{
    if (spngagent_enabled()) {
        (new \OPNsense\Core\Backend())->configdRun('template reload OPNsense/SpngAgent');
        (new \OPNsense\Core\Backend())->configdRun('spngagent start');
    }
}

function spngagent_services()
{
    $services = [];

    if (spngagent_enabled()) {
        $services[] = [
            'description' => gettext('Smokeping-ng Agent'),
            'configd' => [
                'start' => ['spngagent start'],
                'restart' => ['spngagent restart'],
                'stop' => ['spngagent stop'],
            ],
            'name' => 'spngagent',
            'pidfile' => '/var/run/@@SERVICE_NAME@@.pid',
        ];
    }

    return $services;
}
