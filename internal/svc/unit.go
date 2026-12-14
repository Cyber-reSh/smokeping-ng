package svc

import "strings"

// systemdScript is the unit file written for systemd. The {{...}} placeholders are filled in by the service
// library; the data folder is inserted here. The service gets only the capability it needs for ICMP and is
// kept away from the rest of the system.
func systemdScript(o Options) string {
	const script = `[Unit]
Description={{Description}}
After=network-online.target
Wants=network-online.target
ConditionFileIsExecutable={{Path | cmdEscape}}

[Service]
ExecStart={{Path | cmdEscape}}{{range Arguments}} {{. | cmd}}{{end}}
{{if UserName}}User={{UserName}}
{{end}}Restart=on-failure
RestartSec=5
AmbientCapabilities=CAP_NET_RAW
CapabilityBoundingSet=CAP_NET_RAW
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=@DATADIR@

[Install]
WantedBy=multi-user.target
`
	return strings.ReplaceAll(script, "@DATADIR@", o.DataDir)
}
