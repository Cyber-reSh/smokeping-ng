package api

import (
	"os"
	"regexp"
	"testing"
)

// docs/openapi.yaml describes the API; every route has to be in it and it must name no route that does not exist.
func TestTheAPIDescriptionNamesExactlyTheRoutes(t *testing.T) {
	code, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := map[string]bool{}
	for _, m := range regexp.MustCompile(`HandleFunc\("(GET|POST|PUT|PATCH|DELETE) (/[^"]+)"`).FindAllStringSubmatch(string(code), -1) {
		routes[m[1]+" "+m[2]] = true
	}
	doc, err := os.ReadFile("../../docs/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	described := map[string]bool{}
	path := ""
	for _, m := range regexp.MustCompile(`(?m)^(?:  (/\S*):|    (get|post|put|patch|delete):)\r?$`).FindAllStringSubmatch(string(doc), -1) {
		if m[1] != "" {
			path = m[1]
			continue
		}
		described[map[string]string{"get": "GET", "post": "POST", "put": "PUT", "patch": "PATCH", "delete": "DELETE"}[m[2]]+" "+path] = true
	}
	if len(routes) < 40 {
		t.Fatalf("only %d routes found in server.go", len(routes))
	}
	for r := range routes {
		if !described[r] {
			t.Errorf("docs/openapi.yaml does not describe %s", r)
		}
	}
	for d := range described {
		if !routes[d] {
			t.Errorf("docs/openapi.yaml describes %s, which does not exist", d)
		}
	}
}
