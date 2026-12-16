# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

- Operators at a desk who chase a network problem: they compare graphs, add hosts and tune checks in long sessions, in office or daylight.
- People on call who arrive from a notification on their phone and need to see within seconds what is down.
- A wall monitor or operations room that shows the overview all day and is read from a distance.
- Administrators who install Smokeping-ng themselves from the public repository; the first impression decides whether they keep it.

## Product Purpose

Smokeping-ng measures latency and packet loss to hosts, websites, DNS servers and APIs and draws the classic smoke graph: the median round-trip time as a line, the spread of all answers as smoke around it, loss as the line color. Around that graph it makes monitoring easy: add an endpoint by pasting a name, see at once which hosts have problems, and get told when something breaks.

## Positioning

The SmokePing smoke graph, unchanged in what it shows, inside a modern tool: one binary or one container, a REST API and an MCP server, folders that hand checks to their hosts, several uplinks and remote agents in one graph.

## Operating Context

Self-hosted on a server or in Docker, opened in a desktop browser most of the time, on a phone when an alarm arrives, and on a wall screen in some teams. Notifications go out by ntfy, Telegram, Mattermost, email and webhooks and link back into the interface.

## Capabilities and Constraints

- Ping, TCP, HTTP and DNS checks; paths over several uplinks; agents at other places; alert rules; path traces; import from SmokePing.
- States per host: answers, degraded, down, cannot measure, no data, switched off.
- Everything in the project is English; the interface is i18n-ready.
- Every behavior value is a setting with a default, bounds and help text.

## Brand Commitments

- Visual standard (decided 2026-12-16): the category standard of operator tools, played straight. The craft bar is the Cloudflare dashboard and Linear: calm, precise, familiar controls. Their look is the measure of quality and is not copied.
- The smoke graph keeps the SmokePing reading: median line, smoke, loss colors from the settings.

## Evidence on Hand

Real product, real data from running instances. No customers, benchmarks or testimonials exist; none may be invented.

## Product Principles

1. The state of a host is true and visible at a glance; the worst comes first.
2. The graph is the product; everything around it gets out of its way.
3. Familiar controls over invention: an operator knows where everything is.
4. Every error names its cause and the next step.

## Accessibility & Inclusion

WCAG 2.2 AA: states never by color alone, keyboard reachable graph tools, readable contrast in light and dark.
