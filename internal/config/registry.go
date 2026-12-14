package config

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
	rule       func(value string) *ruleError
}

func bound(v float64) *float64 { return &v }

// Registry returns every setting with its default. The order is stable and used by the interface.
func Registry() []Setting {
	return []Setting{
		{
			Key: "server.listen", Restart: true, Default: ":8080", Kind: KindString, rule: ruleListen,
			Help: "Address and port the web interface and API listen on, for example :8080 or 127.0.0.1:8080.",
		},
		{
			Key: "server.read_header_timeout_seconds", Restart: true, Default: "10", Kind: KindInt, Unit: "s", Min: bound(1), Max: bound(300),
			Help: "Seconds a client may take to send its request headers before the connection is closed.",
		},
		{
			Key: "server.shutdown_timeout_seconds", Restart: true, Default: "10", Kind: KindInt, Unit: "s", Min: bound(1), Max: bound(300),
			Help: "Seconds the server waits for running requests when it stops.",
		},
		{
			Key: "data.dir", Restart: true, Default: "./data", Kind: KindString,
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
			Key: "probe.icmp.count", Default: "20", Kind: KindInt, Min: bound(3), Max: bound(100),
			Help: "Number of pings sent per round. More pings make the smoke bands more detailed.",
		},
		{
			Key: "probe.icmp.packet_size", Default: "56", Kind: KindInt, Min: bound(16), Max: bound(1400),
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
			Key: "probe.icmp.receive_buffer_kb", Restart: true, Default: "4096", Kind: KindInt, Min: bound(64), Max: bound(1048576),
			Help: "Size in kilobytes asked for the receive buffer of the ping socket. A larger buffer keeps answers from getting lost when many checks answer at once. The system caps it at net.core.rmem_max.",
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
			Key: "notify.queue_size", Restart: true, Default: "1000", Kind: KindInt, Min: bound(10), Max: bound(100000),
			Help: "How many notifications may wait for delivery. When more arrive, the newest are dropped and the log says so.",
		},
		{
			Key: "security.key_file", Restart: true, Default: "secret.key", Kind: KindString,
			Help: "The file with the key that seals the addresses of notification channels. A relative path lies in the data folder. Keep the file in the backup together with the database; without it the saved addresses cannot be read.",
		},
		{
			Key: "detect.ping_count", Default: "3", Kind: KindInt, Min: bound(1), Max: bound(10),
			Help: "Number of test pings sent when a new endpoint is added, to tell whether it answers.",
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
			Key: "retention.consolidate_interval_minutes", Default: "5", Kind: KindInt, Unit: "min", Min: bound(1), Max: bound(1440),
			Help: "Minutes between two runs that condense old rounds and delete expired data.",
		},
		{
			Key: "target.allowed_networks", Default: "", Kind: KindList, AllowEmpty: true, rule: ruleCIDRs,
			Help: "Networks that may be monitored, as CIDR list. Empty allows every network.",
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
			Key: "graph.default_range_hours", Default: "3", Kind: KindInt, Unit: "h", Min: bound(1), Max: bound(8760),
			Help: "Hours a graph shows when the browser does not ask for a range.",
		},
		{
			Key: "graph.default_points", Default: "800", Kind: KindInt, Min: bound(50), Max: bound(5000),
			Help: "Number of points a graph asks for when the browser does not say. More points give finer detail and more data to load.",
		},
		{
			Key: "api.max_series_points", Default: "5000", Kind: KindInt, Min: bound(100), Max: bound(50000),
			Help: "Upper limit for the number of points one graph request may return.",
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
