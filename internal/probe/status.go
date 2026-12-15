package probe

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

// StatusRange is a range of HTTP status codes, both ends included. A single code has Lo equal to Hi.
type StatusRange struct{ Lo, Hi int }

// Contains reports whether the code lies inside the range.
func (r StatusRange) Contains(code int) bool { return code >= r.Lo && code <= r.Hi }

// StatusOK reports whether the code lies inside one of the ranges.
func StatusOK(list []StatusRange, code int) bool {
	for _, r := range list {
		if r.Contains(code) {
			return true
		}
	}
	return false
}

// ParseStatusList reads a list of status codes and ranges such as "200-399, 401".
func ParseStatusList(text string) ([]StatusRange, error) {
	bad := func(why string) error {
		return apperr.New("invalid_setting", "The status list "+why, "Use codes and ranges such as 200-399, 401.")
	}
	var out []StatusRange
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, bad("contains an empty item.")
		}
		loText, hiText, isRange := strings.Cut(part, "-")
		lo, err := strconv.Atoi(strings.TrimSpace(loText))
		if err != nil {
			return nil, bad(fmt.Sprintf("holds %q, which is not a status code.", part))
		}
		hi := lo
		if isRange {
			if hi, err = strconv.Atoi(strings.TrimSpace(hiText)); err != nil {
				return nil, bad(fmt.Sprintf("holds %q, which is not a range of status codes.", part))
			}
		}
		if lo < 100 || hi > 599 || lo > hi {
			return nil, bad(fmt.Sprintf("holds %q, but codes run from 100 to 599 and a range must rise.", part))
		}
		out = append(out, StatusRange{lo, hi})
	}
	return out, nil
}
