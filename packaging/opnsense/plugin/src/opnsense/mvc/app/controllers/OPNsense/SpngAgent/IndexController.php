<?php

/*
 * Smokeping-ng satellite: page Services > Smokeping-ng Satellite.
 * SPDX-License-Identifier: AGPL-3.0-only
 */

namespace OPNsense\SpngAgent;

class IndexController extends \OPNsense\Base\IndexController
{
    public function indexAction()
    {
        $this->view->pick('OPNsense/SpngAgent/index');
        $this->view->settings = $this->getForm('general');
    }
}
