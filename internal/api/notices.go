package api

import (
	"errors"
	"strings"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/settings"
	"github.com/brightcolor/spng/internal/store"
)

// notice is a remark on something that was saved: what is wrong with it for now and what to do.
type notice struct {
	Message string `json:"message"`
	Hint    string `json:"hint"`
}

// sourceNotice says that a source address does not belong to this machine. Such an address is saved all the same,
// because the interface that has it can be down for a while; measurements from it fail until then. The answers that
// show the address carry the remark for as long as it holds.
func sourceNotice(address string) *notice {
	var ae *apperr.Error
	if !errors.As(probe.CheckSourceAddress(address), &ae) {
		return nil
	}
	return &notice{Message: ae.Message, Hint: ae.Hint}
}

// settingView is a setting as the API shows it.
type settingView struct {
	settings.Item
	Warning *notice `json:"warning,omitempty"`
}

func viewSetting(it settings.Item) settingView {
	v := settingView{Item: it}
	if strings.HasSuffix(it.Key, ".source_address") {
		v.Warning = sourceNotice(it.Value)
	}
	return v
}

// viewPath is a path as the API shows it.
func viewPath(p store.Path, usage int) pathView {
	v := pathView{Path: p, Usage: usage}
	if p.Kind == store.PathServer {
		v.Warning = sourceNotice(p.SourceAddress)
	}
	return v
}
