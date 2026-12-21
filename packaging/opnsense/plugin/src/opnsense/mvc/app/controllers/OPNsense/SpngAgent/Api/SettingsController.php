<?php

/*
 * Smokeping-ng satellite: read and save the settings. The token is write-only: reading returns it empty together with
 * tokenSaved, and saving an empty token keeps the saved one.
 * SPDX-License-Identifier: AGPL-3.0-only
 */

namespace OPNsense\SpngAgent\Api;

use OPNsense\Base\ApiMutableModelControllerBase;

class SettingsController extends ApiMutableModelControllerBase
{
    protected static $internalModelClass = '\OPNsense\SpngAgent\SpngAgent';
    protected static $internalModelName = 'spngagent';

    public function getAction()
    {
        $result = parent::getAction();
        $saved = trim((string)$this->getModel()->general->token) !== '';
        if (isset($result['spngagent']['general']['token'])) {
            $result['spngagent']['general']['token'] = '';
        }
        $result['tokenSaved'] = $saved;
        return $result;
    }

    public function setAction()
    {
        if ($this->request->isPost() && isset($_POST['spngagent']['general']) && is_array($_POST['spngagent']['general'])) {
            $token = trim((string)($_POST['spngagent']['general']['token'] ?? ''));
            $_POST['spngagent']['general']['token'] = $token !== '' ? $token : (string)$this->getModel()->general->token;
        }
        return parent::setAction();
    }
}
