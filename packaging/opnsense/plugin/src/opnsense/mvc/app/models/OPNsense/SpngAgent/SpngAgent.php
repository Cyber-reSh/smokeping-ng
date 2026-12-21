<?php

/*
 * Smokeping-ng satellite: model of the settings. Server and token are needed once the satellite is switched on.
 * SPDX-License-Identifier: AGPL-3.0-only
 */

namespace OPNsense\SpngAgent;

use OPNsense\Base\BaseModel;
use OPNsense\Base\Messages\Message;

class SpngAgent extends BaseModel
{
    public function performValidation($validateFullModel = false)
    {
        $messages = parent::performValidation($validateFullModel);
        if ((string)$this->general->enabled !== '1') {
            return $messages;
        }
        if (trim((string)$this->general->server) === '') {
            $messages->appendMessage(new Message(
                'Enter the address of your Smokeping-ng server, for example https://spng.example.org.',
                'general.server'
            ));
        }
        if (trim((string)$this->general->token) === '') {
            $messages->appendMessage(new Message(
                'Paste the token of the satellite; the server shows it once when you add the satellite.',
                'general.token'
            ));
        }
        return $messages;
    }
}
