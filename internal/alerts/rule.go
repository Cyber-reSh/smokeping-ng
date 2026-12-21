// Package alerts turns measured rounds into alarms: it checks every round against the alert rules, keeps
// the state of each rule and check, and writes the alarms that start and end to the history.
package alerts

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/store"
)

// maxMedianMs is the highest median limit a rule may name; a larger value cannot occur because a ping
// that takes longer than the timeout counts as lost.
const maxMedianMs = 60000

// Validate checks a rule against the rules of the language and the settings, and says in a readable way what to change.
func Validate(r store.AlertRule, vals config.Values) error {
	maxRounds := vals.Int("alerts.max_rounds")
	switch r.Metric {
	case store.MetricLoss:
		if r.RaiseAbove < 0 || r.RaiseAbove > 100 {
			return bad("The loss limit that starts an alarm is %s %%, but it must lie between 0 and 100.", num(r.RaiseAbove), "Enter a share of lost pings in percent, for example 20.")
		}
		if r.ClearBelow < 0 || r.ClearBelow > 100 {
			return bad("The loss limit that ends an alarm is %s %%, but it must lie between 0 and 100.", num(r.ClearBelow), "Enter a share of lost pings in percent, for example 5.")
		}
	case store.MetricMedian:
		if r.RaiseAbove <= 0 || r.RaiseAbove > maxMedianMs {
			return bad("The round trip time that starts an alarm is %s ms, but it must lie between 0 and %d.", num(r.RaiseAbove), "Enter a time in milliseconds, for example 100.", maxMedianMs)
		}
		if r.ClearBelow <= 0 || r.ClearBelow > maxMedianMs {
			return bad("The round trip time that ends an alarm is %s ms, but it must lie between 0 and %d.", num(r.ClearBelow), "Enter a time in milliseconds, for example 80.", maxMedianMs)
		}
	default:
		return apperr.New("invalid_metric", fmt.Sprintf("The metric %q is unknown.", r.Metric), "Use loss or median.")
	}
	if r.ClearBelow > r.RaiseAbove {
		return apperr.New("invalid_limits",
			fmt.Sprintf("The value that ends an alarm (%s) is higher than the value that starts it (%s).", num(r.ClearBelow), num(r.RaiseAbove)),
			"Choose an ending value that is equal to or lower than the starting value. Otherwise the alarm would end at once and start again.")
	}
	if r.RaiseRounds < 1 || r.RaiseRounds > maxRounds {
		return apperr.New("invalid_rounds", fmt.Sprintf("%d rounds in a row are not allowed to start an alarm.", r.RaiseRounds),
			fmt.Sprintf("Enter a number from 1 to %d. The highest number is the setting alerts.max_rounds.", maxRounds))
	}
	if r.CheckKind != "" && !config.ValidCheckKind(r.CheckKind) {
		return apperr.New("invalid_check_kind", fmt.Sprintf("The check kind %q is not available for alarms.", r.CheckKind),
			fmt.Sprintf("Use one of: %s. Leave it empty to cover every kind of check.", strings.Join(config.CheckKinds, ", ")))
	}
	if r.ClearRounds < 1 || r.ClearRounds > maxRounds {
		return apperr.New("invalid_rounds", fmt.Sprintf("%d rounds in a row are not allowed to end an alarm.", r.ClearRounds),
			fmt.Sprintf("Enter a number from 1 to %d. The highest number is the setting alerts.max_rounds.", maxRounds))
	}
	return nil
}

func bad(format, value, hint string, extra ...any) error {
	args := append([]any{value}, extra...)
	return apperr.New("invalid_limit", fmt.Sprintf(format, args...), hint)
}

// num writes a number without trailing zeros.
func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// Sentence describes a rule in plain words.
func Sentence(r store.AlertRule) string {
	var b strings.Builder
	switch r.Metric {
	case store.MetricLoss:
		fmt.Fprintf(&b, "Loss above %s %%", num(r.RaiseAbove))
	default:
		fmt.Fprintf(&b, "Median above %s ms", num(r.RaiseAbove))
	}
	fmt.Fprintf(&b, " for %s in a row starts an alarm; it ends when the value stays at or below %s%s for %s in a row.",
		rounds(r.RaiseRounds), num(r.ClearBelow), unit(r.Metric), rounds(r.ClearRounds))
	b.WriteString(" " + scope(r.CheckKind))
	return b.String()
}

// scope says which checks a rule looks at.
func scope(kind string) string {
	switch kind {
	case "icmp":
		return "It looks at ping checks only."
	case "tcp":
		return "It looks at TCP checks only."
	case "http":
		return "It looks at HTTP checks only."
	case "dns":
		return "It looks at DNS checks only."
	case "imap":
		return "It looks at IMAP sign-in checks only."
	case "jmap":
		return "It looks at JMAP sign-in checks only."
	case "pop3":
		return "It looks at POP3 sign-in checks only."
	case "smtp":
		return "It looks at SMTP sign-in checks only."
	case "ftp":
		return "It looks at FTP sign-in checks only."
	case "ssh":
		return "It looks at SSH sign-in checks only."
	case "sftp":
		return "It looks at SFTP sign-in checks only."
	case "redis":
		return "It looks at Redis sign-in checks only."
	case "postgres":
		return "It looks at PostgreSQL sign-in checks only."
	case "mysql":
		return "It looks at MySQL sign-in checks only."
	case "ldap":
		return "It looks at LDAP sign-in checks only."
	case "ntp":
		return "It looks at NTP checks only."
	case "tls":
		return "It looks at TLS checks only."
	case "socket":
		return "It looks at socket checks only."
	}
	return "It looks at every kind of check."
}

func rounds(n int) string {
	if n == 1 {
		return "1 round"
	}
	return fmt.Sprintf("%d rounds", n)
}

func unit(metric string) string {
	if metric == store.MetricLoss {
		return " %"
	}
	return " ms"
}
