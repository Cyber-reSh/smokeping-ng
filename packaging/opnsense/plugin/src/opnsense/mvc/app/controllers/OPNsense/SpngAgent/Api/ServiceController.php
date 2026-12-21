<?php

/*
 * Smokeping-ng satellite: control the service, read its state and its log, test the connection.
 * The work as root is done by scripts/spngagent/agent.py through configd.
 * SPDX-License-Identifier: AGPL-3.0-only
 */

namespace OPNsense\SpngAgent\Api;

use OPNsense\Base\ApiMutableServiceControllerBase;
use OPNsense\Core\Backend;
use OPNsense\SpngAgent\SpngAgent;

class ServiceController extends ApiMutableServiceControllerBase
{
    protected static $internalServiceClass = '\OPNsense\SpngAgent\SpngAgent';
    protected static $internalServiceTemplate = 'OPNsense/SpngAgent';
    protected static $internalServiceEnabled = 'general.enabled';
    protected static $internalServiceName = 'spngagent';

    private function fromScript(string $raw, string $problem): array
    {
        $data = json_decode(trim($raw), true);
        if (!is_array($data)) {
            return ['status' => 'error', 'message' => $problem . ' Open System > Log Files > Backend for the reason.'];
        }
        return $data;
    }

    public function infoAction()
    {
        return $this->fromScript(
            (new Backend())->configdRun('spngagent info'),
            'The state of the Smokeping-ng satellite cannot be read.'
        );
    }

    public function logAction()
    {
        return $this->fromScript(
            (new Backend())->configdRun('spngagent log'),
            'The log of the Smokeping-ng satellite cannot be read.'
        );
    }

    private function failedCheck(string $message, string $hint): array
    {
        return ['ok' => false, 'checks' => [['name' => 'config', 'ok' => false, 'skipped' => false,
            'message' => $message, 'hint' => $hint]]];
    }

    /**
     * Tests the values of the form without saving them: an empty token means the saved one.
     */
    public function checkAction()
    {
        if (!$this->request->isPost()) {
            return $this->failedCheck('The test starts with the button Test connection.', 'Press Test connection on the page.');
        }
        $post = $this->request->getPost('spngagent');
        $general = is_array($post) && isset($post['general']) && is_array($post['general']) ? $post['general'] : [];
        $model = new SpngAgent();
        $token = trim((string)($general['token'] ?? ''));
        if ($token === '') {
            $token = (string)$model->general->token;
        }
        $model->setNodes(['general' => [
            'enabled' => '1',
            'server' => trim((string)($general['server'] ?? '')),
            'token' => $token,
            'allow' => trim((string)($general['allow'] ?? '')),
        ]]);
        $problems = [];
        foreach ($model->performValidation() as $message) {
            $problems[] = $message->getMessage();
        }
        if ($problems) {
            return $this->failedCheck(implode(' ', $problems), 'Correct the marked fields and test again.');
        }
        $dir = '@@PATH_CHECK_DIR@@';
        if (!is_dir($dir) && !@mkdir($dir, 0700, true)) {
            return $this->failedCheck("The folder $dir cannot be created.", 'Reinstall the plugin under System > Firmware > Plugins.');
        }
        $file = tempnam($dir, 'check-');
        if ($file === false) {
            return $this->failedCheck("No file can be created in $dir.", 'Check the free space of the firewall.');
        }
        chmod($file, 0600);
        $lines = ['server = ' . (string)$model->general->server, 'token = ' . (string)$model->general->token];
        $allow = trim((string)$model->general->allow);
        if ($allow !== '') {
            $lines[] = 'allow = ' . str_replace(',', ', ', $allow);
        }
        file_put_contents($file, implode("\n", $lines) . "\n");
        try {
            $raw = (new Backend())->configdpRun('spngagent check', [$file]);
        } finally {
            if (file_exists($file)) {
                @unlink($file);
            }
        }
        $data = json_decode(trim((string)$raw), true);
        if (!is_array($data) || !isset($data['checks'])) {
            return $this->failedCheck(
                'The connection test gave no readable answer.',
                'Open System > Log Files > Backend for the reason, then test again.'
            );
        }
        return $data;
    }
}
