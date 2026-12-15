package config

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

// The keys of Check.Settings for a ping check. Each one overrides the global setting named in kindKeys for
// this check only; a key that is missing follows the setting.
const (
	CheckCount         = "count"
	CheckPacketSize    = "packetSize"
	CheckIPVersion     = "ipVersion"
	CheckSourceAddress = "sourceAddress"
)

// settingText turns a JSON value (number, text or null) into the text the global rules check.
func settingText(label string, raw any) (string, error) {
	switch v := raw.(type) {
	case nil:
		return "", nil
	case string:
		return strings.TrimSpace(v), nil
	case float64:
		if v != math.Trunc(v) {
			return "", apperr.New("invalid_setting", fmt.Sprintf("%s must be a whole number, got %v.", label, v), "Enter digits only.")
		}
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case int:
		return strconv.Itoa(v), nil
	}
	return "", apperr.New("invalid_setting", fmt.Sprintf("%s has a value of the wrong type.", label), "Use a number or a text.")
}

// CheckOverrides are the own settings of a check in typed form. Zero values and empty texts mean: follow
// the global setting.
type CheckOverrides struct {
	Count         int
	PacketSize    int
	IPVersion     string // "", "auto", "4" or "6"
	SourceAddress string
}

// ParseCheckSettings reads the stored settings of a check. Values that do not fit are ignored, so a damaged
// entry cannot stop the measurement; they were checked when they were saved.
func ParseCheckSettings(in map[string]any) CheckOverrides {
	num := func(key string) int {
		switch v := in[key].(type) {
		case float64:
			return int(v)
		case int:
			return v
		}
		return 0
	}
	str := func(key string) string { s, _ := in[key].(string); return s }
	return CheckOverrides{Count: num(CheckCount), PacketSize: num(CheckPacketSize), IPVersion: str(CheckIPVersion), SourceAddress: str(CheckSourceAddress)}
}

// Effective is what a check measures with: its own settings where it has them, the global settings otherwise.
type Effective struct {
	Count         int
	PacketSize    int
	IPVersion     int // 0 (auto), 4 or 6
	SourceAddress string
}

// Resolve combines the own settings with the global ones.
func (o CheckOverrides) Resolve(v Values) Effective {
	e := Effective{Count: o.Count, PacketSize: o.PacketSize, SourceAddress: o.SourceAddress}
	if e.Count == 0 {
		e.Count = v.Int("probe.icmp.count")
	}
	if e.PacketSize == 0 {
		e.PacketSize = v.Int("probe.icmp.packet_size")
	}
	version := o.IPVersion
	if version == "" {
		version = v.String("probe.icmp.ip_version")
	}
	switch version {
	case "4":
		e.IPVersion = 4
	case "6":
		e.IPVersion = 6
	}
	if e.SourceAddress == "" {
		e.SourceAddress = v.String("probe.icmp.source_address")
	}
	return e
}
