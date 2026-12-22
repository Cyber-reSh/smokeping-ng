package config

import "github.com/brightcolor/spng/internal/probe"

// Kind is the value type of a setting.
type Kind int

const (
	// KindString is free text, checked by the setting's own rule.
	KindString Kind = iota
	// KindInt is a whole number, checked against Min and Max.
	KindInt
	// KindList is a comma-separated list, checked by the setting's own rule.
	KindList
)

// Setting describes one setting: its default, its bounds and what it does.
type Setting struct {
	Key        string
	Default    string
	Help       string // what the setting does, shown next to the field in the interface
	Kind       Kind
	Unit       string   // for KindInt: "s", "ms", "min", "h" or "d"; empty when the number has no time unit
	Min, Max   *float64 // for KindInt
	Options    []string // for KindString: the allowed values; empty means any
	AllowEmpty bool     // an empty value is valid (and is the default)
	Restart    bool     // the value is read once at start; a change takes effect after a restart
	// Startup marks a value that the start depends on. It comes from the configuration file or the environment
	// and cannot be saved in the interface, where a wrong value would keep the server from starting again.
	Startup bool
	rule    func(value string) *ruleError
}

func bound(v float64) *float64 { return &v }

// Registry returns every setting with its default. The order is stable and used by the interface.
func Registry() []Setting {
	return append(baseRegistry(), loginSettings()...)
}

func baseRegistry() []Setting {
	return []Setting{
		{
			Key: "server.listen", Restart: true, Startup: true, Default: ":8080", Kind: KindString, rule: ruleListen,
			Help: "Address and port the web interface and API listen on, for example :8080 or 127.0.0.1:8080.",
		},
		{
			Key: "server.trusted_proxies", Default: "127.0.0.0/8, ::1/128", Kind: KindList, AllowEmpty: true, rule: ruleCIDRs,
			Help: "Proxies whose X-Forwarded-For header names the address of the client, as CIDR list. Requests from other addresses count with the address of the connection. The default is a proxy on the same machine; enter a proxy in a container network or on another machine here. Empty trusts no proxy.",
		},
		{
			Key: "server.read_header_timeout_seconds", Restart: true, Default: "10", Kind: KindInt, Unit: "s", Min: bound(1), Max: bound(300),
			Help: "Seconds a client may take to send its request headers before the connection is closed.",
		},
		{
			Key: "server.read_timeout_seconds", Restart: true, Default: "60", Kind: KindInt, Unit: "s", Min: bound(1), Max: bound(3600),
			Help: "Seconds a client may take to send a whole request, an uploaded RRD file included, before the connection is closed.",
		},
		{
			Key: "server.write_timeout_seconds", Restart: true, Default: "300", Kind: KindInt, Unit: "s", Min: bound(10), Max: bound(3600),
			Help: "Seconds the server may take to answer a request. A trace or a test of a check must fit into it.",
		},
		{
			Key: "server.idle_timeout_seconds", Restart: true, Default: "120", Kind: KindInt, Unit: "s", Min: bound(1), Max: bound(3600),
			Help: "Seconds an unused connection is kept open for the next request.",
		},
		{
			Key: "server.shutdown_timeout_seconds", Restart: true, Default: "10", Kind: KindInt, Unit: "s", Min: bound(1), Max: bound(300),
			Help: "Seconds the server waits for running requests when it stops.",
		},
		{
			Key: "server.compress_min_bytes", Default: "1400", Kind: KindInt, Min: bound(0), Max: bound(1048576),
			Help: "Answers from this size in bytes on are compressed for browsers that support it (gzip, and brotli for the files of the interface), which makes the interface load faster over slow connections. 0 switches the compression off, for example when a proxy in front compresses already.",
		},
		{
			Key: "server.content_security_policy", Kind: KindString, AllowEmpty: true, rule: ruleHeaderValue,
			Default: "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'",
			Help:    "The header Content-Security-Policy of every answer. It tells the browser to load scripts, styles and data only from this server, so that foreign code cannot run in the interface. Empty sends no such header, for a proxy that sets its own.",
		},
		{
			Key: "server.frame_options", Default: "DENY", Kind: KindString, AllowEmpty: true, Options: []string{"DENY", "SAMEORIGIN"},
			Help: "The header X-Frame-Options: DENY keeps other sites from showing the interface inside a frame, SAMEORIGIN allows it for pages of this address. To embed it elsewhere, empty this setting and change frame-ancestors in server.content_security_policy.",
		},
		{
			Key: "server.referrer_policy", Default: "same-origin", Kind: KindString, AllowEmpty: true,
			Options: []string{"no-referrer", "same-origin", "strict-origin", "strict-origin-when-cross-origin", "origin", "origin-when-cross-origin", "no-referrer-when-downgrade"},
			Help:    "The header Referrer-Policy: how much of the address of a page the browser tells another site when a link leads there. same-origin tells other sites nothing. Empty sends no such header.",
		},
		{
			Key: "server.asset_cache_days", Default: "365", Kind: KindInt, Unit: "d", Min: bound(0), Max: bound(365),
			Help: "Days a browser keeps the scripts, styles and fonts of the interface without asking again. Their names change with every version, so an update shows at once. 0 makes browsers ask every time.",
		},
		{
			Key: "data.dir", Restart: true, Startup: true, Default: "./data", Kind: KindString,
			Help: "Folder where the database and other files are stored. It must be writable by the service user.",
		},
		{
			Key: "check.step_seconds", Default: "30", Kind: KindInt, Unit: "s", Min: bound(5), Max: bound(3600),
			Help: "Seconds between two measurement rounds of a check. Shorter steps give finer graphs and more traffic.",
		},
		{
			Key: "check.max_parallel", Restart: true, Default: "2000", Kind: KindInt, Min: bound(1), Max: bound(100000),
			Help: "Maximum number of checks that measure at the same moment. A round in progress costs little memory, so the default fits thousands of checks. Lower it on small devices, raise it for tens of thousands of checks.",
		},
		{
			Key: "check.max_checks", Default: "10000", Kind: KindInt, Min: bound(0), Max: bound(1000000),
			Help: "Most checks that can be added in all, on hosts and folders. Rows for places and the copies a folder hands to its hosts do not count. 0 switches the limit off.",
		},
		{
			Key: "check.max_checks_per_address", Default: "50", Kind: KindInt, Min: bound(0), Max: bound(100000),
			Help: "Most checks that can be added for one address, over all hosts with that address. Together with target.max_connections_per_second this keeps one address from being flooded. 0 switches the limit off.",
		},
		{
			Key: "health.late_start_seconds", Default: "5", Kind: KindInt, Unit: "s", Min: bound(1), Max: bound(600),
			Help: "A round that starts this many seconds after its planned time counts as late and raises a warning.",
		},
		{
			Key: "health.window_minutes", Default: "15", Kind: KindInt, Unit: "min", Min: bound(1), Max: bound(1440),
			Help: "How many minutes a missed round keeps raising a warning.",
		},
		{
			Key: "health.utilization_warning_percent", Default: "80", Kind: KindInt, Min: bound(10), Max: bound(100),
			Help: "Warn when this share of the measuring slots (check.max_parallel) is in use on average, before rounds start late.",
		},
		{
			Key: "health.notify_after_minutes", Default: "5", Kind: KindInt, Unit: "min", Min: bound(0), Max: bound(1440),
			Help: "A problem of the server itself, for example that rounds cannot be saved or start late, is sent to the notification channels when it lasts this many minutes. Its end is announced after the server was well for as long. 0 sends nothing; the interface and /healthz still show the problem.",
		},
		{
			Key: "status.recent_rounds", Default: "3", Kind: KindInt, Min: bound(1), Max: bound(60),
			Help: "Number of newest rounds that decide the state shown in the list and on the overviews: OK, degraded, down or no data.",
		},
		{
			Key: "status.degraded_loss_percent", Default: "5", Kind: KindInt, Min: bound(1), Max: bound(100),
			Help: "Packet loss in percent over the newest rounds from which an endpoint counts as degraded.",
		},
		{
			Key: "status.down_loss_percent", Default: "100", Kind: KindInt, Min: bound(1), Max: bound(100),
			Help: "Packet loss in percent over the newest rounds from which an endpoint counts as down. When it is not above the degraded limit, every loss from here on counts as down.",
		},
		{
			Key: "status.slow_median_ms", Default: "0", Kind: KindInt, Unit: "ms", Min: bound(0), Max: bound(600000),
			Help: "Median round trip time in milliseconds above which an endpoint counts as degraded. 0 switches this off, so only loss decides.",
		},
		{
			Key: "status.stale_steps", Default: "3", Kind: KindInt, Min: bound(1), Max: bound(100),
			Help: "An endpoint whose newest round is older than this many measuring steps shows no data instead of an old state.",
		},
		{
			Key: "probe.icmp.count", Default: "20", Kind: KindInt, Min: bound(3), Max: bound(probe.MaxPingCount),
			Help: "Number of pings sent per round. More pings make the smoke bands more detailed.",
		},
		{
			Key: "probe.icmp.packet_size", Default: "56", Kind: KindInt, Min: bound(16), Max: bound(probe.MaxPacketSize),
			Help: "Bytes of data in every ping, not counting the 8 byte ICMP header and the IP header. 56 is the classic ping size. Larger packets reveal problems with the path size (MTU); the lower bound of 16 holds the marker that assigns answers to their round.",
		},
		{
			Key: "probe.icmp.ip_version", Default: "auto", Kind: KindString, Options: []string{"auto", "4", "6"},
			Help: "Which IP version pings use. auto takes the first address the name resolves to, 4 and 6 insist on that version. Single hosts can override this.",
		},
		{
			Key: "probe.icmp.source_address", Default: "", Kind: KindString, AllowEmpty: true, rule: ruleIPAddress,
			Help: "IP address of this machine that pings leave from, useful on machines with several interfaces. Empty lets the system choose. Single hosts can override this.",
		},
		{
			Key: "probe.icmp.packet_interval_ms", Default: "200", Kind: KindInt, Unit: "ms", Min: bound(10), Max: bound(5000),
			Help: "Pause between two pings of one round in milliseconds. Count times interval must stay below the check step.",
		},
		{
			Key: "probe.icmp.timeout_ms", Default: "1000", Kind: KindInt, Unit: "ms", Min: bound(100), Max: bound(30000),
			Help: "How long to wait for an answer in milliseconds before a ping counts as lost.",
		},
		{
			Key: "probe.icmp.dns_cache_seconds", Default: "300", Kind: KindInt, Unit: "s", Min: bound(0), Max: bound(86400),
			Help: "How long a resolved host name is remembered before the name server is asked again. 0 asks every round. A changed address of a host is picked up after this time.",
		},
		{
			Key: "probe.icmp.dns_timeout_ms", Default: "10000", Kind: KindInt, Unit: "ms", Min: bound(500), Max: bound(60000),
			Help: "How long a ping check gives the name server for an answer. The default leaves a machine with two name servers time to ask the second one. A round that knows an address from before waits only as long as for a ping and goes to that address; the answer counts for the next round.",
		},
		{
			Key: "probe.icmp.dns_outage_hours", Default: "24", Kind: KindInt, Unit: "h", Min: bound(0), Max: bound(720),
			Help: "How long pings go on to the last known address of a named host while the name server gives no answer, so that an outage of the name server does not look like an outage of every host. The check says so meanwhile. A name the name server reports as missing counts as lost at once. 0 counts every round without an answer of the name server as lost.",
		},
		{
			Key: "probe.icmp.receive_buffer_kb", Restart: true, Default: "4096", Kind: KindInt, Min: bound(64), Max: bound(1048576),
			Help: "Size in kilobytes asked for the receive buffer of the ping socket. A larger buffer keeps answers from getting lost when many checks answer at once. The system caps it at net.core.rmem_max.",
		},
		{
			Key: "probe.tcp.count", Default: "5", Kind: KindInt, Min: bound(1), Max: bound(100),
			Help: "Number of connections opened per round of a TCP check. Each connection that is accepted gives one value in the graph.",
		},
		{
			Key: "probe.tcp.interval_ms", Default: "200", Kind: KindInt, Unit: "ms", Min: bound(10), Max: bound(5000),
			Help: "Pause between two connections of one round of a TCP check in milliseconds.",
		},
		{
			Key: "probe.tcp.timeout_ms", Default: "2000", Kind: KindInt, Unit: "ms", Min: bound(100), Max: bound(30000),
			Help: "How long a TCP check waits for a connection in milliseconds before it counts as lost.",
		},
		{
			Key: "probe.tcp.ip_version", Default: "auto", Kind: KindString, Options: []string{"auto", "4", "6"},
			Help: "Which IP version TCP checks use. auto takes the first address the name resolves to. Single checks can override this.",
		},
		{
			Key: "probe.tcp.source_address", Default: "", Kind: KindString, AllowEmpty: true, rule: ruleIPAddress,
			Help: "IP address of this machine that TCP checks leave from. Empty lets the system choose. Single checks can override this.",
		},
		{
			Key: "probe.http.count", Default: "3", Kind: KindInt, Min: bound(1), Max: bound(20),
			Help: "Number of requests sent per round of an HTTP check. Every answer with an accepted status gives one value in the graph.",
		},
		{
			Key: "probe.http.interval_ms", Default: "1000", Kind: KindInt, Unit: "ms", Min: bound(10), Max: bound(60000),
			Help: "Pause between two requests of one round of an HTTP check in milliseconds.",
		},
		{
			Key: "probe.http.timeout_ms", Default: "5000", Kind: KindInt, Unit: "ms", Min: bound(100), Max: bound(60000),
			Help: "How long an HTTP check waits for the answer header in milliseconds before the request counts as lost.",
		},
		{
			Key: "probe.http.ok_status", Default: "200-399", Kind: KindString, rule: ruleStatusList,
			Help: "Status codes that count as an answer, as codes and ranges, for example 200-399, 401. Every other status counts as a lost request. Single checks can override this.",
		},
		{
			Key: "probe.http.follow_redirects", Default: "3", Kind: KindInt, Min: bound(0), Max: bound(20),
			Help: "How many redirects an HTTP check follows. 0 follows none and judges the redirect itself by the accepted statuses.",
		},
		{
			Key: "probe.http.verify_certificate", Default: "on", Kind: KindString, Options: []string{"on", "off"},
			Help: "Checks the certificate of HTTPS endpoints. An invalid certificate counts as a lost request with the reason. Single checks can override this.",
		},
		{
			Key: "probe.http.max_body_kb", Default: "64", Kind: KindInt, Min: bound(1), Max: bound(4096),
			Help: "How many kilobytes of an answer are read to look for the expected text of a check.",
		},
		{
			Key: "probe.http.version", Default: "1.1", Kind: KindString, Options: []string{"1.1", "2"},
			Help: "The HTTP version HTTP checks speak. 1.1 is what every earlier version used; 2 needs https and negotiates HTTP/2 with the server. Single checks can override this.",
		},
		{
			Key: "probe.http.user_agent", Default: "Smokeping-ng/{version}", Kind: KindString,
			Help: "The name HTTP checks send as User-Agent. {version} is replaced by the version of Smokeping-ng.",
		},
		{
			Key: "probe.http.cert_warn_days", Default: "14", Kind: KindInt, Unit: "d", Min: bound(1), Max: bound(365),
			Help: "The card of an HTTPS check marks the certificate when it expires within this many days.",
		},
		{
			Key: "probe.http.ip_version", Default: "auto", Kind: KindString, Options: []string{"auto", "4", "6"},
			Help: "Which IP version HTTP checks use. auto takes the first address the name resolves to. Single checks can override this.",
		},
		{
			Key: "probe.http.source_address", Default: "", Kind: KindString, AllowEmpty: true, rule: ruleIPAddress,
			Help: "IP address of this machine that HTTP checks leave from. Empty lets the system choose. Single checks can override this.",
		},
		{
			Key: "probe.dns.count", Default: "5", Kind: KindInt, Min: bound(1), Max: bound(100),
			Help: "Number of queries sent per round of a DNS check.",
		},
		{
			Key: "probe.dns.interval_ms", Default: "200", Kind: KindInt, Unit: "ms", Min: bound(10), Max: bound(5000),
			Help: "Pause between two queries of one round of a DNS check in milliseconds.",
		},
		{
			Key: "probe.dns.timeout_ms", Default: "2000", Kind: KindInt, Unit: "ms", Min: bound(100), Max: bound(30000),
			Help: "How long a DNS check waits for an answer in milliseconds before the query counts as lost.",
		},
		{
			Key: "probe.dns.resolver", Default: "", Kind: KindString, AllowEmpty: true, rule: ruleResolverAddress,
			Help: "The DNS server that checks on a host name ask, as IP address or ip:port. Empty uses the resolver of the system. A check on an IP address asks that address.",
		},
		{
			Key: "probe.dns.ip_version", Default: "auto", Kind: KindString, Options: []string{"auto", "4", "6"},
			Help: "Which IP version DNS checks use to reach the server. auto takes the version of the server address. Single checks can override this.",
		},
		{
			Key: "probe.dns.source_address", Default: "", Kind: KindString, AllowEmpty: true, rule: ruleIPAddress,
			Help: "IP address of this machine that DNS checks leave from. Empty lets the system choose. Single checks can override this.",
		},
		{
			Key: "probe.imap.count", Default: "3", Kind: KindInt, Min: bound(1), Max: bound(10),
			Help: "Number of sign-ins per round of an IMAP check. Every sign-in is a real login to the mailbox, so keep this low. A refused sign-in ends the round.",
		},
		{
			Key: "probe.imap.interval_ms", Default: "1000", Kind: KindInt, Unit: "ms", Min: bound(10), Max: bound(60000),
			Help: "Pause between two sign-ins of one round of an IMAP check in milliseconds.",
		},
		{
			Key: "probe.imap.timeout_ms", Default: "10000", Kind: KindInt, Unit: "ms", Min: bound(100), Max: bound(60000),
			Help: "How long one sign-in of an IMAP check may take in milliseconds, connection and TLS included, before it counts as lost.",
		},
		{
			Key: "probe.imap.port", Default: "993", Kind: KindInt, Min: bound(1), Max: bound(65535),
			Help: "The port an IMAP check connects to. Single checks can override this.",
		},
		{
			Key: "probe.imap.tls", Default: "implicit", Kind: KindString, Options: []string{"implicit", "starttls"},
			Help: "How IMAP checks encrypt: implicit starts TLS right away (port 993), starttls upgrades a plain connection with STARTTLS (port 143). A server without encryption is refused. Single checks can override this.",
		},
		{
			Key: "probe.imap.verify_certificate", Default: "on", Kind: KindString, Options: []string{"on", "off"},
			Help: "Checks the certificate of the mail server. An invalid certificate counts as a lost sign-in with the reason, and the password is not sent. Single checks can override this.",
		},
		{
			Key: "probe.imap.ip_version", Default: "auto", Kind: KindString, Options: []string{"auto", "4", "6"},
			Help: "Which IP version IMAP checks use. auto takes the first address the name resolves to. Single checks can override this.",
		},
		{
			Key: "probe.imap.source_address", Default: "", Kind: KindString, AllowEmpty: true, rule: ruleIPAddress,
			Help: "IP address of this machine that IMAP checks leave from. Empty lets the system choose. Single checks can override this.",
		},
		{
			Key: "probe.jmap.count", Default: "3", Kind: KindInt, Min: bound(1), Max: bound(10),
			Help: "Number of sign-ins per round of a JMAP check. Every sign-in is a real login to the mailbox, so keep this low. A refused sign-in ends the round.",
		},
		{
			Key: "probe.jmap.interval_ms", Default: "1000", Kind: KindInt, Unit: "ms", Min: bound(10), Max: bound(60000),
			Help: "Pause between two sign-ins of one round of a JMAP check in milliseconds.",
		},
		{
			Key: "probe.jmap.timeout_ms", Default: "10000", Kind: KindInt, Unit: "ms", Min: bound(100), Max: bound(60000),
			Help: "How long one sign-in of a JMAP check may take in milliseconds, connection and TLS included, before it counts as lost.",
		},
		{
			Key: "probe.jmap.port", Default: "443", Kind: KindInt, Min: bound(1), Max: bound(65535),
			Help: "The port a JMAP check connects to. Single checks can override this.",
		},
		{
			Key: "probe.jmap.path", Default: "/.well-known/jmap", Kind: KindString, rule: ruleURLPath,
			Help: "The path of the JMAP session resource. Single checks can override this.",
		},
		{
			Key: "probe.jmap.verify_certificate", Default: "on", Kind: KindString, Options: []string{"on", "off"},
			Help: "Checks the certificate of the mail server. An invalid certificate counts as a lost sign-in with the reason, and the password is not sent. Single checks can override this.",
		},
		{
			Key: "probe.jmap.ip_version", Default: "auto", Kind: KindString, Options: []string{"auto", "4", "6"},
			Help: "Which IP version JMAP checks use. auto takes the first address the name resolves to. Single checks can override this.",
		},
		{
			Key: "probe.jmap.source_address", Default: "", Kind: KindString, AllowEmpty: true, rule: ruleIPAddress,
			Help: "IP address of this machine that JMAP checks leave from. Empty lets the system choose. Single checks can override this.",
		},
		{
			Key: "probe.tcp.lookup", Default: "include", Kind: KindString, Options: []string{"include", "exclude"},
			Help: "Whether the time of the name lookup counts in the time of TCP checks. include counts it, as every version before did. exclude leaves it out, so that a slow name server does not move the graph; the breakdown of the time still shows it. Single checks can override this.",
		},
		{
			Key: "probe.http.lookup", Default: "include", Kind: KindString, Options: []string{"include", "exclude"},
			Help: "Whether the time of the name lookup counts in the time of HTTP checks. include counts it, as every version before did. exclude leaves it out, so that a slow name server does not move the graph; the breakdown of the time still shows it. Single checks can override this.",
		},
		{
			Key: "probe.imap.lookup", Default: "include", Kind: KindString, Options: []string{"include", "exclude"},
			Help: "Whether the time of the name lookup counts in the time of IMAP checks. include counts it, as every version before did. exclude leaves it out, so that a slow name server does not move the graph; the breakdown of the time still shows it. Single checks can override this.",
		},
		{
			Key: "probe.jmap.lookup", Default: "include", Kind: KindString, Options: []string{"include", "exclude"},
			Help: "Whether the time of the name lookup counts in the time of JMAP checks. include counts it, as every version before did. exclude leaves it out, so that a slow name server does not move the graph; the breakdown of the time still shows it. Single checks can override this.",
		},
		{
			Key: "probe.mail.pause_after_refusal_minutes", Default: "30", Kind: KindInt, Unit: "min", Min: bound(5), Max: bound(1440),
			Help: "After the server refused a sign-in, sign-in checks (IMAP, JMAP, POP3, SMTP, FTP, SSH, SFTP, Redis, PostgreSQL, MySQL and LDAP) that sign in with the credentials of the check stop signing in for this many minutes, so that the server does not block this machine and the check cannot be used to try passwords. Changing the check ends the pause.",
		},
		{
			Key: "store.connections", Default: "8", Kind: KindInt, Min: bound(1), Max: bound(256),
			Help: "How many connections to the database stay open and are used at the same time. They serve the pages and the API; writing takes one at a time. More connections answer more requests at once and need more memory. Requests beyond this number wait for a free connection.",
		},
		{
			Key: "store.write_queue_rounds", Restart: true, Default: "10000", Kind: KindInt, Min: bound(100), Max: bound(1000000),
			Help: "How many finished rounds wait for the database at most. When the database falls behind and the queue is full, checks pause until there is room.",
		},
		{
			Key: "store.write_batch_rounds", Restart: true, Default: "1000", Kind: KindInt, Min: bound(1), Max: bound(100000),
			Help: "Maximum number of rounds written to the database in one step. Larger steps are faster when thousands of checks finish around the same time.",
		},
		{
			Key: "alerts.default_raise_rounds", Default: "3", Kind: KindInt, Min: bound(1), Max: bound(1000),
			Help: "Rounds in a row a value must stay beyond the limit before an alarm starts. New alert rules in the interface begin with this number.",
		},
		{
			Key: "alerts.default_clear_rounds", Default: "3", Kind: KindInt, Min: bound(1), Max: bound(1000),
			Help: "Rounds in a row a value must stay back inside the limit before an alarm ends. New alert rules in the interface begin with this number.",
		},
		{
			Key: "alerts.default_check_kind", Default: "", Kind: KindString, AllowEmpty: true, Options: CheckKinds,
			Help: "The kind of check that new alert rules apply to: icmp (ping), tcp, http, dns, imap, jmap, pop3, smtp, ftp, ssh, sftp, redis, postgres, mysql, ldap, ntp, tls or socket. Empty makes new rules apply to every kind of check.",
		},
		{
			Key: "alerts.max_rounds", Default: "100", Kind: KindInt, Min: bound(1), Max: bound(1000),
			Help: "The highest number of rounds in a row an alert rule may ask for.",
		},
		{
			Key: "alerts.history_days", Default: "90", Kind: KindInt, Unit: "d", Min: bound(1), Max: bound(3650),
			Help: "How long the history of started and ended alarms is kept.",
		},
		{
			Key: "alerts.history_page_size", Default: "100", Kind: KindInt, Min: bound(1), Max: bound(1000),
			Help: "How many entries of the alarm history the alarms page and the API show at once.",
		},
		{
			Key: "alerts.place_settle_seconds", Default: "60", Kind: KindInt, Unit: "s", Min: bound(0), Max: bound(600),
			Help: "How long a started or ended alarm waits for the other places of its check, so that one message names every place.",
		},
		{
			Key: "satellite.offline_after_seconds", Default: "180", Kind: KindInt, Unit: "s", Min: bound(60), Max: bound(3600),
			Help: "How long a satellite may stay silent before Smokeping-ng sends one message that it is offline.",
		},
		{
			Key: "satellite.poll_seconds", Default: "15", Kind: KindInt, Unit: "s", Min: bound(5), Max: bound(300),
			Help: "How often a satellite asks the server for its checks. Changes reach the satellite at its next question.",
		},
		{
			Key: "satellite.push_seconds", Default: "10", Kind: KindInt, Unit: "s", Min: bound(1), Max: bound(300),
			Help: "How often a satellite delivers the rounds it measured.",
		},
		{
			Key: "satellite.buffer_hours", Default: "24", Kind: KindInt, Unit: "h", Min: bound(0), Max: bound(168),
			Help: "How long a satellite keeps rounds it could not deliver, for example while the server is down. Older rounds are dropped; 0 keeps none.",
		},
		{
			Key: "satellite.credentials_need_tls", Default: "on", Kind: KindString, Options: []string{"on", "off"},
			Help: "Whether a satellite gets checks with credentials (passwords, headers, bodies) only when it reaches the server over TLS. on keeps such checks from a satellite that connects over plain http, because the credentials would cross the network unencrypted; the page Satellites names the reason. The server believes the header X-Forwarded-Proto only from a proxy in server.trusted_proxies. off hands the checks out over any connection.",
		},
		{
			Key: "satellite.max_clock_skew_seconds", Default: "30", Kind: KindInt, Unit: "s", Min: bound(5), Max: bound(600),
			Help: "How far the clock of a satellite may differ from the server. Rounds of a satellite beyond it are refused, and the page Satellites shows why.",
		},
		{
			Key: "satellite.max_problem_characters", Default: "500", Kind: KindInt, Min: bound(100), Max: bound(4000),
			Help: "Characters the server keeps of the reason a satellite gives for a lost or missing round; the rest is cut off.",
		},
		{
			Key: "satellite.download_url", Default: "https://github.com/brightcolor/spng/releases/download/v{version}/spng_{version}_{os}_{arch}.{format}", Kind: KindString, rule: ruleDownloadURL,
			Help: "Where the setup commands of a satellite download the program from. {version}, {os}, {arch} and {format} are filled in. Change it to serve the files from your own mirror.",
		},
		{
			Key: "satellite.image", Default: "ghcr.io/brightcolor/spng", Kind: KindString, rule: ruleImageName,
			Help: "The container image the setup command of a satellite names, without the version tag.",
		},
		{
			Key: "uplink.test_address", Default: "1.1.1.1", Kind: KindString, rule: ruleHostOrIP,
			Help: "The address the test button of an uplink measures when no other is given.",
		},
		{
			Key: "trace.enabled", Default: "on", Kind: KindString, Options: []string{"on", "off"},
			Help: "Switches the path trace on or off. A trace measures the route to a host hop by hop, when an alarm starts and when the button on the host page is pressed.",
		},
		{
			Key: "trace.on_alarm", Default: "on", Kind: KindString, Options: []string{"on", "off"},
			Help: "Measures the path to a host automatically when an alarm starts and adds it to the notification. The button on the host page works either way.",
		},
		{
			Key: "trace.max_hops", Default: "30", Kind: KindInt, Min: bound(1), Max: bound(64),
			Help: "The highest number of routers a trace follows before it stops.",
		},
		{
			Key: "trace.probes_per_hop", Default: "3", Kind: KindInt, Min: bound(1), Max: bound(10),
			Help: "How many test packets a trace sends to every router on the path. More packets show loss more reliably.",
		},
		{
			Key: "trace.timeout_ms", Default: "1000", Kind: KindInt, Unit: "ms", Min: bound(100), Max: bound(10000),
			Help: "How long a trace waits for the answers of one hop before the packets count as lost.",
		},
		{
			Key: "trace.give_up_after_silent_hops", Default: "5", Kind: KindInt, Min: bound(1), Max: bound(30),
			Help: "A trace stops when this many routers in a row do not answer, for example behind a firewall that drops the test packets.",
		},
		{
			Key: "trace.resolve_names", Default: "on", Kind: KindString, Options: []string{"on", "off"},
			Help: "Looks up the host name of every router on the path. Turn it off when the name server is slow.",
		},
		{
			Key: "trace.queue_max_seconds", Default: "300", Kind: KindInt, Unit: "s", Min: bound(10), Max: bound(86400),
			Help: "A path trace for an alarm that has waited longer than this for a free place is left out.",
		},
		{
			Key: "trace.min_interval_seconds", Default: "300", Kind: KindInt, Unit: "s", Min: bound(0), Max: bound(86400),
			Help: "The least time between two automatic traces of the same host, so that an alarm that flaps does not trace again and again. 0 traces at every alarm start. The button on the host page ignores this limit.",
		},
		{
			Key: "trace.max_concurrent", Default: "2", Kind: KindInt, Min: bound(1), Max: bound(16),
			Help: "How many traces run at the same moment. More alarms wait for a free place. When all places are taken, the button on the host page asks to try again.",
		},
		{
			Key: "trace.keep_days", Default: "30", Kind: KindInt, Unit: "d", Min: bound(1), Max: bound(3650),
			Help: "How long saved traces are kept.",
		},
		{
			Key: "trace.notification_wait_seconds", Default: "10", Kind: KindInt, Unit: "s", Min: bound(0), Max: bound(120),
			Help: "How long a notification about a started alarm waits for the trace of that alarm. When the trace is not ready in this time, the notification goes out without the path. 0 does not wait.",
		},
		{
			Key: "trace.highlight_loss_percent", Default: "30", Kind: KindInt, Min: bound(1), Max: bound(100),
			Help: "A router counts as a problem when at least this share of the test packets is lost there and the routers after it do not answer better.",
		},
		{
			Key: "trace.highlight_jump_ms", Default: "50", Kind: KindInt, Unit: "ms", Min: bound(1), Max: bound(5000),
			Help: "A router counts as a problem when its average round trip is this many milliseconds longer than that of the router before it.",
		},
		{
			Key: "notify.send_timeout_seconds", Default: "15", Kind: KindInt, Unit: "s", Min: bound(1), Max: bound(300),
			Help: "How long one attempt to deliver a notification may take before it counts as failed.",
		},
		{
			Key: "notify.retries", Default: "2", Kind: KindInt, Min: bound(0), Max: bound(10),
			Help: "How many more times a notification is tried after a failed delivery. 0 tries once.",
		},
		{
			Key: "notify.retry_wait_seconds", Default: "5", Kind: KindInt, Unit: "s", Min: bound(1), Max: bound(300),
			Help: "How long to wait before a failed notification is tried again.",
		},
		{
			Key: "notify.group_window_seconds", Default: "10", Kind: KindInt, Unit: "s", Min: bound(0), Max: bound(600),
			Help: "Alarms that start or end within this many seconds of the first one are collected and announced together, so that a failing router does not send hundreds of messages. A single alarm waits this long before it is announced. 0 announces every alarm at once.",
		},
		{
			Key: "notify.group_threshold", Default: "3", Kind: KindInt, Min: bound(1), Max: bound(1000),
			Help: "Up to this many alarms of one kind (started or ended) in one collection are announced one by one. More become a single summary message.",
		},
		{
			Key: "notify.group_list_max", Default: "10", Kind: KindInt, Min: bound(1), Max: bound(200),
			Help: "How many hosts a summary message names. The rest is counted and refers to the alarm history.",
		},
		{
			Key: "notify.shutdown_wait_seconds", Restart: true, Default: "8", Kind: KindInt, Unit: "s", Min: bound(0), Max: bound(300),
			Help: "How long waiting notifications are still sent when the server stops. Keep it below the stop timeout of the service manager or container.",
		},
		{
			Key: "notify.queue_size", Restart: true, Default: "1000", Kind: KindInt, Min: bound(10), Max: bound(100000),
			Help: "How many alarms may wait to be collected and announced. When more arrive, the newest are dropped and the log says so.",
		},
		{
			Key: "notify.waiting_retry_seconds", Default: "60", Kind: KindInt, Unit: "s", Min: bound(5), Max: bound(3600),
			Help: "A notification that did not reach its channel waits in the database and is tried again after this many seconds. Every further failure doubles the wait, up to notify.waiting_retry_max_seconds.",
		},
		{
			Key: "notify.waiting_retry_max_seconds", Default: "900", Kind: KindInt, Unit: "s", Min: bound(5), Max: bound(86400),
			Help: "The longest wait between two attempts to deliver a waiting notification.",
		},
		{
			Key: "notify.waiting_keep_hours", Default: "24", Kind: KindInt, Unit: "h", Min: bound(1), Max: bound(720),
			Help: "How long a notification is tried again while its channel cannot be reached. After that it is given up, and the channel shows a note.",
		},
		{
			Key: "notify.waiting_check_seconds", Default: "30", Kind: KindInt, Unit: "s", Min: bound(1), Max: bound(3600),
			Help: "How often the server looks whether waiting notifications are due for another attempt.",
		},
		{
			Key: "backup.dir", Default: "backups", Kind: KindString,
			Help: "The folder for the copies of the database and the key file. A relative path lies in the data folder. A copy in the data folder protects against a damaged database and a mistake; copy the folder to another machine as well, so that a lost disk does not take both.",
		},
		{
			Key: "backup.interval_hours", Default: "24", Kind: KindInt, Unit: "h", Min: bound(0), Max: bound(8760),
			Help: "The server makes a copy of the database and the key file whenever the newest copy is older than this many hours. 0 makes none; the command spng backup still makes one on demand.",
		},
		{
			Key: "backup.keep", Default: "7", Kind: KindInt, Min: bound(1), Max: bound(1000),
			Help: "How many copies are kept. Older ones are removed after every new copy. Each copy needs about as much space as the database.",
		},
		{
			Key: "backup.retry_minutes", Default: "60", Kind: KindInt, Unit: "min", Min: bound(1), Max: bound(1440),
			Help: "How long the server waits after a failed copy before it tries again.",
		},
		{
			Key: "security.key_file", Restart: true, Startup: true, Default: "secret.key", Kind: KindString,
			Help: "The file with the key that seals the addresses of notification channels, header values, mail passwords and the keys of authenticator apps. A relative path lies in the data folder. Keep the file in the backup together with the database; without it these values cannot be read, and two-step sign-in has to be reset with spng totp-reset.",
		},
		{
			Key: "detect.ping_count", Default: "3", Kind: KindInt, Min: bound(1), Max: bound(10),
			Help: "Number of test pings sent when a new endpoint is added, to tell whether it answers.",
		},
		{
			Key: "detect.ports", Default: "22, 80, 443", Kind: KindList, rule: rulePortList,
			Help: "Ports that are tried when a new endpoint is added. Every open port becomes a proposed check.",
		},
		{
			Key: "detect.https_ports", Default: "443, 8443", Kind: KindList, rule: rulePortList,
			Help: "Open ports from the list of tried ports that are proposed as HTTPS checks.",
		},
		{
			Key: "detect.http_ports", Default: "80, 8080", Kind: KindList, rule: rulePortList,
			Help: "Open ports from the list of tried ports that are proposed as HTTP checks. Other open ports are proposed as TCP checks.",
		},
		{
			Key: "detect.port_timeout_ms", Default: "500", Kind: KindInt, Unit: "ms", Min: bound(50), Max: bound(10000),
			Help: "How long a port is tried when a new endpoint is added before it counts as closed.",
		},
		{
			Key: "retention.stage_days", Default: "30", Kind: KindInt, Unit: "d", Min: bound(1), Max: bound(365),
			Help: "Days to keep the breakdown of the time of a check into lookup, connection, TLS and the other stages. The total time of a check lives on in the condensed levels; the breakdown is kept only this long.",
		},
		{
			Key: "retention.raw_days", Default: "14", Kind: KindInt, Unit: "d", Min: bound(1), Max: bound(365),
			Help: "Days to keep the individual measurement rounds. Older data lives on in the condensed levels.",
		},
		{
			Key: "retention.rollups", Default: "300:90,3600:730,86400:3650", Kind: KindList, rule: ruleRollups,
			Help: "Condensed levels as bucket-seconds:days pairs, for example 300:90 keeps 5-minute buckets for 90 days.",
		},
		{
			Key: "retention.late_rounds_minutes", Default: "60", Kind: KindInt, Unit: "min", Min: bound(0), Max: bound(10080),
			Help: "Rounds that arrive up to this long after their time are still counted in the condensed values, for example from a satellite that was cut off. 0 condenses every bucket once.",
		},
		{
			Key: "trash.keep_days", Default: "0", Kind: KindInt, Unit: "d", Min: bound(0), Max: bound(3650),
			Help: "Days a deleted folder, host or check stays in the trash before it is deleted for good, measurements included. 0 keeps it until you delete it yourself.",
		},
		{
			Key: "store.write_retries", Restart: true, Default: "5", Kind: KindInt, Min: bound(0), Max: bound(100),
			Help: "How often saving finished rounds is tried again before the overview, the log and /healthz report the problem. The rounds keep waiting in memory, up to store.write_queue_rounds, and are saved as soon as the database takes them. When Smokeping-ng stops, this is the number of last tries.",
		},
		{
			Key: "store.write_retry_wait_ms", Restart: true, Default: "2000", Kind: KindInt, Unit: "ms", Min: bound(10), Max: bound(60000),
			Help: "The pause between two tries to save finished rounds.",
		},
		{
			Key: "retention.consolidate_interval_minutes", Default: "5", Kind: KindInt, Unit: "min", Min: bound(1), Max: bound(1440),
			Help: "Minutes between two runs that condense old rounds and delete expired data.",
		},
		{
			Key: "target.dns_cache_seconds", Default: "300", Kind: KindInt, Unit: "s", Min: bound(0), Max: bound(86400),
			Help: "How long the address of a named host is remembered for the limits per address (target.max_packets_per_second and target.max_connections_per_second). The checks themselves still ask the name server, so the lookup time they measure stays true. 0 asks before every round.",
		},
		{
			Key: "target.allowed_networks", Default: "", Kind: KindList, AllowEmpty: true, rule: ruleCIDRs,
			Help: "Networks that may be monitored, as CIDR list. Empty allows every network that target.denied_networks does not refuse.",
		},
		{
			Key: "target.denied_networks", Default: "0.0.0.0/8, 127.0.0.0/8, 169.254.0.0/16, ::/128, ::1/128, fe80::/10", Kind: KindList, AllowEmpty: true, rule: ruleCIDRs,
			Help: "Networks that are never monitored, as CIDR list, even when target.allowed_networks contains them. The default keeps checks away from this machine itself (loopback) and from link-local addresses such as the metadata service of a cloud server (169.254.169.254).",
		},
		{
			Key: "target.max_packets_per_second", Default: "100", Kind: KindInt, Min: bound(0), Max: bound(100000),
			Help: "Most ping packets all checks together send to one address per second, averaged over target.rate_window_seconds. A round that would go beyond it is skipped and the check says why. 0 switches the limit off.",
		},
		{
			Key: "target.max_connections_per_second", Default: "20", Kind: KindInt, Min: bound(0), Max: bound(10000),
			Help: "Most connections, requests, DNS queries and sign-ins all checks together send to one address per second, averaged over target.rate_window_seconds. A round that would go beyond it is skipped and the check says why. 0 switches the limit off.",
		},
		{
			Key: "target.rate_window_seconds", Default: "10", Kind: KindInt, Unit: "s", Min: bound(1), Max: bound(300),
			Help: "Seconds over which the limits per address are averaged. A longer window lets larger rounds through now and then; the average stays the same.",
		},
		{
			Key: "import.max_entries", Default: "1000", Kind: KindInt, Min: bound(1), Max: bound(100000),
			Help: "Most hosts one bulk import may hold. A longer list is refused with a hint to split it.",
		},
		{
			Key: "import.smokeping_ping_probes", Default: "FPing,FPing6,FPingContinuous", Kind: KindList, rule: ruleProbeNames,
			Help: "SmokePing probes whose hosts are imported as ping checks. Hosts of every other probe are left out with a remark.",
		},
		{
			Key: "import.rrd_max_file_mb", Default: "32", Kind: KindInt, Unit: "MB", Min: bound(1), Max: bound(512),
			Help: "Largest RRD file of SmokePing that one upload may hold. A bigger file is refused with a hint.",
		},
		{
			Key: "import.rrd_function", Default: "AVERAGE", Kind: KindString, Options: []string{"AVERAGE", "MAX", "MIN", "LAST"},
			Help: "Which archives of an RRD file are taken over. SmokePing keeps one set per kind; AVERAGE is the one its graphs show.",
		},
		{
			Key: "import.rrd_ping_prefix", Default: "ping", Kind: KindString, rule: ruleDataSourceName,
			Help: "Start of the names of the data sources that hold the round-trip times of a round, followed by a number (ping1, ping2, ...).",
		},
		{
			Key: "import.rrd_loss_source", Default: "loss", Kind: KindString, AllowEmpty: true, rule: ruleDataSourceName,
			Help: "Name of the data source with the lost packets per round. Empty when the files have none; the loss is then derived from the missing answers.",
		},
		{
			Key: "import.rrd_median_source", Default: "median", Kind: KindString, AllowEmpty: true, rule: ruleDataSourceName,
			Help: "Name of the data source with the median per round. Empty when the files have none; the median is then taken from the answers.",
		},
		{
			Key: "auth.password_min_length", Default: "12", Kind: KindInt, Min: bound(8), Max: bound(128),
			Help: "Minimum number of characters for passwords.",
		},
		{
			Key: "auth.session_ttl_hours", Default: "12", Kind: KindInt, Unit: "h", Min: bound(1), Max: bound(720),
			Help: "Hours until a login session expires.",
		},
		{
			Key: "auth.max_failed_logins", Default: "5", Kind: KindInt, Min: bound(1), Max: bound(100),
			Help: "Failed logins in a row before the account is locked for a while.",
		},
		{
			Key: "auth.lockout_minutes", Default: "10", Kind: KindInt, Unit: "min", Min: bound(1), Max: bound(1440),
			Help: "Minutes an account stays locked after too many failed logins.",
		},
		{
			Key: "auth.max_concurrent_logins", Default: "4", Kind: KindInt, Min: bound(1), Max: bound(64),
			Help: "Sign-ins whose password is checked at the same time. Each check needs about 19 MB of memory; further sign-ins wait.",
		},
		{
			Key: "auth.max_failures_per_address", Default: "10", Kind: KindInt, Min: bound(1), Max: bound(1000),
			Help: "Failed sign-ins and setup codes from one address within auth.address_window_minutes before that address has to wait.",
		},
		{
			Key: "auth.address_window_minutes", Default: "15", Kind: KindInt, Unit: "min", Min: bound(1), Max: bound(1440),
			Help: "Minutes the failed sign-ins of an address are counted.",
		},
		{
			Key: "auth.address_ipv6_prefix", Default: "64", Kind: KindInt, Min: bound(32), Max: bound(128),
			Help: "IPv6 addresses count together per network of this prefix length, because one connection usually has a whole /64.",
		},
		{
			Key: "auth.totp_issuer", Default: "Smokeping-ng", Kind: KindString, rule: ruleIssuer,
			Help: "Name an authenticator app shows above the codes of this server. Give each server its own name, for example Smokeping-ng Office. Applies to apps set up afterwards.",
		},
		{
			Key: "auth.totp_algorithm", Default: "SHA1", Kind: KindString, Options: []string{"SHA1", "SHA256", "SHA512"},
			Help: "Hash for the codes of authenticator apps (RFC 6238). Many apps only know SHA1. Applies to apps set up afterwards.",
		},
		{
			Key: "auth.totp_digits", Default: "6", Kind: KindInt, Min: bound(6), Max: bound(8),
			Help: "Digits of a code from the authenticator app. Many apps only know 6. Applies to apps set up afterwards.",
		},
		{
			Key: "auth.totp_period_seconds", Default: "30", Kind: KindInt, Unit: "s", Min: bound(15), Max: bound(120),
			Help: "Seconds a code of the authenticator app stays the same. Many apps only know 30. Applies to apps set up afterwards.",
		},
		{
			Key: "auth.totp_drift_steps", Default: "1", Kind: KindInt, Min: bound(0), Max: bound(10),
			Help: "How many earlier and later codes count as well, for clocks that run a little ahead or behind. 1 accepts the code before and after the current one; 0 only the current one.",
		},
		{
			Key: "auth.totp_setup_minutes", Default: "10", Kind: KindInt, Unit: "min", Min: bound(1), Max: bound(1440),
			Help: "Minutes to confirm a new authenticator app with its first code. After that the setup has to start again.",
		},
		{
			Key: "auth.totp_recovery_codes", Default: "10", Kind: KindInt, Min: bound(1), Max: bound(50),
			Help: "Recovery codes an account gets when it turns on two-step sign-in. Each one replaces the app code for one sign-in.",
		},
		{
			Key: "graph.default_range_hours", Default: "3", Kind: KindInt, Unit: "h", Min: bound(1), Max: bound(8760),
			Help: "Hours a graph shows when the browser does not ask for a range.",
		},
		{
			Key: "graph.default_points", Default: "800", Kind: KindInt, Min: bound(50), Max: bound(5000),
			Help: "Number of points a graph asks for when the browser does not say. More points give finer detail and more data to load.",
		},
		{
			Key: "api.max_series_checks", Default: "100", Kind: KindInt, Min: bound(1), Max: bound(2000),
			Help: "How many checks one request for several graphs may name. The overview loads the small graphs of the cards on the screen in one request.",
		},
		{
			Key: "api.max_series_points", Default: "5000", Kind: KindInt, Min: bound(100), Max: bound(50000),
			Help: "Upper limit for the number of points one graph request may return.",
		},
		{
			Key: "api.max_tests_per_minute", Default: "30", Kind: KindInt, Min: bound(0), Max: bound(10000),
			Help: "Most test rounds, traces, port searches, uplink tests and test notifications one account may start per minute. They send traffic at once, so the limit keeps a stolen session from using this machine against others. 0 switches the limit off.",
		},
		{
			Key: "session.cookie_name", Default: "spng_session", Kind: KindString, rule: ruleCookieName,
			Help: "Name of the session cookie.",
		},
		{
			Key: "ui.default_language", Default: "en", Kind: KindString, Options: []string{"en"},
			Help: "Language of the interface for new visitors.",
		},
		{
			Key: "graph.loss_color_steps", Default: "0:#2fbf4a,0.05:#2f8fe0,0.15:#6a4fe0,0.4:#c040d0,1:#e03030", Kind: KindList, rule: ruleLossColors,
			Help: "Line color by packet loss as loss-share:color pairs. A round uses the first step whose share is at least its loss.",
		},
	}
}
