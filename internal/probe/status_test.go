package probe

import (
	"errors"
	"strings"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

func TestParseStatusList(t *testing.T) {
	list, err := ParseStatusList("200-399, 401")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0] != (StatusRange{200, 399}) || list[1] != (StatusRange{401, 401}) {
		t.Errorf("list = %v", list)
	}
	for code, want := range map[int]bool{200: true, 399: true, 401: true, 400: false, 404: false, 199: false} {
		if StatusOK(list, code) != want {
			t.Errorf("StatusOK(%d) = %v, want %v", code, !want, want)
		}
	}
}

func TestParseStatusListRefusesBadInputWithAHint(t *testing.T) {
	for _, bad := range []string{"99", "600", "300-200", "x", "", "200-", "200,,300"} {
		_, err := ParseStatusList(bad)
		var ae *apperr.Error
		if !errors.As(err, &ae) || !strings.Contains(ae.Hint, "Use codes and ranges such as 200-399, 401.") {
			t.Errorf("ParseStatusList(%q) err = %v, want a hint with the form", bad, err)
		}
	}
}
