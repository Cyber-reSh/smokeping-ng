<?php

/*
 * Smokeping-ng agent: entry in the list of services. OPNsense starts the agent at boot through /etc/rc.conf.d.
 * SPDX-License-Identifier: AGPL-3.0-only
 */

function spngagent_enabled()
{
    global $config;

    return isset($config['OPNsense']['SpngAgent']['general']['enabled'])
        && $config['OPNsense']['SpngAgent']['general']['enabled'] == '1';
}

function spngagent_services()
{
    $services = [];

    if (spngagent_enabled()) {
        $services[] = [
            'description' => gettext('Smokeping-ng Satellite'),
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
