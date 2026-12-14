package config

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

// The keys of Check.Settings for a ping check. Each one overrides the setting named in checkSettingKeys for
// this check only; a key that is missing follows the setting.
const (
	CheckCount         = "count"
	CheckPacketSize    = "packetSize"
	CheckIPVersion     = "ipVersion"
	CheckSourceAddress = "sourceAddress"
)

// checkSettingKeys maps the keys of a check's own settings to the global setting that gives their default,
// their bounds and their rules.
var checkSettingKeys = map[string]string{
	CheckCount:         "probe.icmp.count",
	CheckPacketSize:    "probe.icmp.packet_size",
	CheckIPVersion:     "probe.icmp.ip_version",
	CheckSourceAddress: "probe.icmp.source_address",
}

// CheckSettingKeys returns the keys a check may override, sorted.
func CheckSettingKeys() []string {
	keys := make([]string, 0, len(checkSettingKeys))
	for k := range checkSettingKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// NormalizeCheckSettings checks the own settings of a check against the rules of the global settings and
// returns them in their stored form. A value that is null or empty is dropped, which makes the check follow
// the global setting again. The error is an *apperr.Error that names the key and what to do.
func NormalizeCheckSettings(in map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for key, raw := range in {
		global, ok := checkSettingKeys[key]
		if !ok {
			return nil, apperr.New("unknown_check_setting",
				fmt.Sprintf("A check has no setting named %q.", key),
				fmt.Sprintf("Use one of: %s.", strings.Join(CheckSettingKeys(), ", ")))
		}
		text, err := settingText(key, raw)
		if err != nil {
			return nil, err
		}
		if text == "" {
			continue
		}
		if err := Validate(global, text); err != nil {
			e := err.(*apperr.Error)
			return nil, apperr.New(e.Code, strings.Replace(e.Message, global, checkSettingLabel(key), 1), e.Hint)
		}
		if n, err := strconv.Atoi(text); err == nil && (key == CheckCount || key == CheckPacketSize) {
			out[key] = n
		} else {
			out[key] = text
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func checkSettingLabel(key string) string {
	switch key {
	case CheckCount:
		return "The number of pings"
	case CheckPacketSize:
		return "The packet size"
	case CheckIPVersion:
		return "The IP version"
	default:
		return "The source address"
	}
}

// settingText turns a JSON value (number, text or null) into the text the global rules check.
func settingText(key string, raw any) (string, error) {
	switch v := raw.(type) {
	case nil:
		return "", nil
	case string:
		return strings.TrimSpace(v), nil
	case float64:
		if v != math.Trunc(v) {
			return "", apperr.New("invalid_setting", fmt.Sprintf("%s must be a whole number, got %v.", checkSettingLabel(key), v), "Enter digits only.")
		}
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case int:
		return strconv.Itoa(v), nil
	}
	return "", apperr.New("invalid_setting", fmt.Sprintf("%s has a value of the wrong type.", checkSettingLabel(key)), "Use a number or a text.")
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
