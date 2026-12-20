# Notifications

Every alarm that starts or ends (see [alerts](alerts.md)) goes to each notification channel that is turned on. A
channel is the address of a messaging or mail service. Smokeping-ng uses the library
[Shoutrrr](https://github.com/nicholas-fedor/shoutrrr), which knows many services: ntfy, Telegram, Mattermost, Slack,
Discord, Microsoft Teams, Matrix, Gotify, Pushover, email (SMTP), generic webhooks and more.

## Add a channel

Open **Alarms**, scroll to **Notifications** and choose **Add channel**. Paste the address of the service, press
**Send test message** and then **Save channel**. The form lists examples; the address formats of all services are in
the [Shoutrrr documentation](https://nicholas-fedor.github.io/shoutrrr/).

| Service | Address |
|---|---|
| ntfy | `ntfy://ntfy.sh/MY-TOPIC` or `ntfy://USER:PASSWORD@ntfy.example.org/MY-TOPIC` |
| Telegram | `telegram://BOT-TOKEN@telegram?chats=CHAT-ID` |
| Mattermost | `mattermost://mattermost.example.org/WEBHOOK-TOKEN` |
| Email | `smtp://USER:PASSWORD@mail.example.org:587/?from=spng@example.org&to=me@example.org` |
| Webhook | `generic+https://example.org/hook` (the message is sent as the request body) |
| Gotify | `gotify://gotify.example.org/APP-TOKEN` |

Mail can end up in the spam or junk folder, so the test message tells you to look there when it does not arrive.

## What a message says

The title says "Alarm started: Core / router" or "Alarm ended: Core / router". The text repeats the sentence from the
alarms page and adds the name of the rule and the time (UTC). Each channel has a switch for messages when an alarm
ends. A channel that is turned off receives nothing.

A message about a started alarm adds one line with the path to the host, for example `Path to 192.0.2.10: 7 hops.
First problem at hop 4 (p-fra.example.net): Loss from this hop on.` The message waits up to
`trace.notification_wait_seconds` for the trace and goes out without the line when the trace is not ready.
See [traceroute.md](traceroute.md).

## Where the address is kept

An address holds tokens and passwords. It is stored encrypted in the database (AES-256-GCM) and is never shown again
in the interface or the API; the list shows only the service. To change it, enter the whole address again.

The key lives in the file named by the setting `security.key_file` (default `secret.key` in the data folder). It is
created on the first start with rights for the owner only. **Keep the file in the backup together with the database.**
Without the key the saved addresses cannot be read; the channel then says so and you enter the address again.

## Many alarms at once

When a router or a link fails, dozens of hosts raise their alarm in the same moment. Smokeping-ng collects the
alarms that start (or end) within `notify.group_window_seconds` of the first one and announces them together:

- Up to `notify.group_threshold` alarms of one kind (started or ended) are sent one by one, as usual.
- More become one summary message per kind, for example "12 alarms started" with the first
  `notify.group_list_max` hosts and their rules, a count of the rest and the time span. The alarm history in the web
  interface lists every alarm.
- Channels that do not want messages about ended alarms get only the "started" summary.

A single alarm waits for the window to pass before it is sent. Set `notify.group_window_seconds` to 0 to announce
every alarm at once.

## Failed messages

Each channel shows the result of its latest message: when it was delivered, or when it failed and why. The text of a
failure never contains the secret parts of the address. A failed message is tried again as the settings say; after the
last try the failure stays on the channel and the log.

## Settings

| Setting | Default | What it does |
|---|---|---|
| `notify.send_timeout_seconds` | 15 | How long one attempt may take. |
| `notify.retries` | 2 | How many more times a failed message is tried. 0 tries once. |
| `notify.retry_wait_seconds` | 5 | Wait before the next try. |
| `notify.group_window_seconds` | 10 | How long alarms are collected before they are announced. 0 announces each at once. |
| `notify.group_threshold` | 3 | Up to this many alarms of one kind are sent one by one; more become a summary. |
| `notify.group_list_max` | 10 | How many hosts a summary names. |
| `notify.queue_size` | 1000 | How many messages may wait. More are dropped and the log says so. |
| `notify.shutdown_wait_seconds` | 8 | How long waiting messages are still sent when the server stops. |
| `security.key_file` | `secret.key` | The key file for the addresses. |

## API

All paths need a signed-in session.

| Method and path | What it does |
|---|---|
| `GET /api/v1/notification-channels` | `{"channels": [...], "services": [...]}`: the channels without addresses and the supported services. |
| `POST /api/v1/notification-channels` | Create: `{"name": "Phone", "url": "ntfy://ntfy.sh/topic"}`. Optional: `enabled`, `sendEnded`. |
| `PATCH /api/v1/notification-channels/{id}` | Change the fields you send. Without `url` the saved address stays. |
| `DELETE /api/v1/notification-channels/{id}` | Delete a channel. |
| `POST /api/v1/notification-tests` | Send a test message to `{"id": 3}` or to `{"url": "..."}`. Answers `{"ok": true, "message": "...", "hint": "..."}`. |
