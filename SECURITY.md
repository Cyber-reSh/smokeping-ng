# Security policy

## Supported versions

Fixes go into the next release. Please run the [latest release](https://github.com/brightcolor/smokeping-ng/releases/latest);
older versions receive no separate patches.

## Reporting a vulnerability

Please report security problems privately through
[GitHub's private vulnerability reporting](https://github.com/brightcolor/smokeping-ng/security/advisories/new)
and keep them out of public issues until a fix is released.

A helpful report names the version, how Smokeping-ng runs (Docker image, service, agent, OPNsense plugin), the steps
that show the problem and what an attacker could reach with it. Leave out real passwords, tokens and host addresses.

You get an answer in the advisory. Once a fix is released, the advisory is published with credit to you, unless you
prefer to stay unnamed.

## Scope

In scope are the server, the agent, the Docker image, the OPNsense plugin os-spng-agent and its package source.
Problems in third-party services that Smokeping-ng sends notifications to belong to those services.

## Hardening

Smokeping-ng limits what its checks can reach and how much they send: networks that are never monitored, a budget
per target address, limits on the number of checks and a budget of tests per account. The defaults keep checks away
from the machine itself and from cloud metadata services. [docs/checks.md](docs/checks.md#protection-of-targets)
describes every setting. On a server reachable from the internet, also set `target.allowed_networks` when only
certain networks should be monitored.
