package detect

import (
	"testing"

	"github.com/brightcolor/spng/internal/config"
)

func TestAPastedURLShapesTheHTTPProposal(t *testing.T) {
	vals, err := config.Load("", func(string) string { return "" }, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := []CheckProposal{{Kind: "icmp"}, proposalFor(443, []int{443}, []int{80}, 30, "example.org", vals)}
	got := withTypedURL(found, "https://example.org/wiki/Main_Page?lang=en", 30, "example.org", vals)
	if len(got) != 2 || got[1].Settings["path"] != "/wiki/Main_Page?lang=en" {
		t.Errorf("the path of the open port must be kept: %+v", got)
	}
	got = withTypedURL([]CheckProposal{{Kind: "icmp"}}, "https://example.org:8443/", 30, "example.org", vals)
	if len(got) != 2 || got[1].Settings["port"] != 8443 || got[1].Settings["scheme"] != "https" {
		t.Errorf("a typed port must be proposed although the scan did not find it: %+v", got)
	}
	if got = withTypedURL(found[:1], "example.org", 30, "example.org", vals); len(got) != 1 {
		t.Errorf("a plain name changes nothing: %+v", got)
	}
}
