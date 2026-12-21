package config

import (
	"strings"
	"testing"
)

func TestPathSettlingSettingHasBounds(t *testing.T) {
	if err := Validate("alerts.place_settle_seconds", "601"); err == nil || !strings.Contains(err.Error(), "600") {
		t.Errorf("601 = %v, want an error naming 600", err)
	}
	if err := Validate("alerts.place_settle_seconds", "0"); err != nil {
		t.Errorf("0 = %v, want accepted", err)
	}
}

func TestPathTestAddressTakesAHostOrAnIP(t *testing.T) {
	for _, ok := range []string{"1.1.1.1", "2001:db8::1", "one.one.one.one"} {
		if err := Validate("uplink.test_address", ok); err != nil {
			t.Errorf("%s = %v, want accepted", ok, err)
		}
	}
	if err := Validate("uplink.test_address", "http://x y"); err == nil || !strings.Contains(err.Error(), "neither a host name nor an IP address") {
		t.Errorf("bad value = %v, want an error explaining the form", err)
	}
}
