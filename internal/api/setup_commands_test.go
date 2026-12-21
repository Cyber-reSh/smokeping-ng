package api

import (
	"strings"
	"testing"
)

func TestDownloadCommandsNameTheReleasedFile(t *testing.T) {
	template := "https://example.org/v{version}/spng_{version}_{os}_{arch}.{format}"
	got := map[string]string{}
	for _, d := range downloads(template, "1.2.3", "https://spng.example.org", "spng_abc") {
		got[d.OS+"/"+d.Arch] = d.Command
	}
	if len(got) != 6 {
		t.Fatalf("systems = %v", got)
	}
	linux := "curl -fLO https://example.org/v1.2.3/spng_1.2.3_linux_arm64.tar.gz\ntar -xzf spng_1.2.3_linux_arm64.tar.gz spng\nsudo ./spng satellite install --server https://spng.example.org --token spng_abc"
	if got["linux/arm64"] != linux {
		t.Errorf("linux = %q", got["linux/arm64"])
	}
	if w := got["windows/amd64"]; !strings.Contains(w, "spng_1.2.3_windows_amd64.zip -OutFile") || !strings.Contains(w, `.\spng\spng.exe satellite install`) {
		t.Errorf("windows = %q", w)
	}
	for _, version := range []string{"", "dev", "test"} {
		if n := len(downloads(template, version, "s", "t")); n != 0 {
			t.Errorf("a build %q has no released files, got %d commands", version, n)
		}
	}
}
