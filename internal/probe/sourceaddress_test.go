package probe

import "testing"

// The wildcard addresses bind to any interface, and a zone only names the interface of an IPv6 address; neither is
// the address of another machine.
func TestSourceAddressesOfThisMachine(t *testing.T) {
	for _, a := range []string{"", "127.0.0.1", "0.0.0.0", "::", "::ffff:127.0.0.1%1"} {
		if err := CheckSourceAddress(a); err != nil {
			t.Errorf("%q: %v", a, err)
		}
	}
	if CheckSourceAddress("192.0.2.10") == nil {
		t.Error("an address of the documentation range belongs to no machine")
	}
}
