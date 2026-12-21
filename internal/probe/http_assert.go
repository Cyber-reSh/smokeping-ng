package probe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// The body types of a request. The type decides the Content-Type header the check sends when it has none of its own.
const (
	BodyRaw  = "raw"
	BodyJSON = "json"
	BodyForm = "form"
)

// The HTTP versions a check can ask for.
const (
	HTTP11 = "1.1"
	HTTP2  = "2"
)

// Answer is what the last request of a round got back. A test round shows it, so a person sees what the check
// looked at; a saved check does not store it.
type Answer struct {
	Proto       string // "HTTP/1.1", "HTTP/2.0"
	Status      int
	ContentType string
	Size        int64 // the length of the body when the header names it or the whole body was read, else the bytes read
	Snippet     string
}

// answerSnippetBytes is how much of the beginning of a body an Answer shows.
const answerSnippetBytes = 600

// ContentTypeOf returns the Content-Type a body type sends, empty for raw.
func ContentTypeOf(bodyType string) string {
	switch bodyType {
	case BodyJSON:
		return "application/json"
	case BodyForm:
		return "application/x-www-form-urlencoded"
	}
	return ""
}

// ValidJSONPath says whether a JSON assertion is written as "path" or "path=value". A path has names and numbers
// (positions of a list) separated by dots, or numbers in brackets: data.items.0.name or data.items[0].name.
func ValidJSONPath(line string) error {
	path, _, _ := strings.Cut(line, "=")
	if _, err := splitJSONPath(strings.TrimSpace(path)); err != nil {
		return err
	}
	return nil
}

func splitJSONPath(path string) ([]string, error) {
	if path == "" {
		return nil, fmt.Errorf("the path is empty")
	}
	path = strings.NewReplacer("[", ".", "]", "").Replace(path)
	parts := strings.Split(path, ".")
	for _, p := range parts {
		if p == "" {
			return nil, fmt.Errorf("%q has an empty part", path)
		}
	}
	return parts, nil
}

// lookupJSON walks a decoded JSON value along a path.
func lookupJSON(root any, parts []string) (any, bool) {
	cur := root
	for _, p := range parts {
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[p]
			if !ok {
				return nil, false
			}
			cur = next
		case []any:
			i, err := strconv.Atoi(p)
			if err != nil || i < 0 || i >= len(node) {
				return nil, false
			}
			cur = node[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

// jsonText writes a JSON value the way a person would write it in an assertion.
func jsonText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return "null"
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// checkBody judges the body against the text, the regular expression and the JSON assertions of a request. It
// returns the reason of the first one that does not hold, empty when all hold.
func checkBody(r *HTTPRequest, body []byte, truncated bool) string {
	if r.ExpectText != "" && !bytes.Contains(body, []byte(r.ExpectText)) {
		return "The answer does not contain the expected text."
	}
	if r.ExpectRegex != "" {
		re, err := regexp.Compile(r.ExpectRegex)
		if err != nil {
			return "The pattern of the check is not valid: " + err.Error() + "."
		}
		if !re.Match(body) {
			return "The answer does not match the pattern " + shorten(r.ExpectRegex) + "."
		}
	}
	if len(r.ExpectJSON) == 0 {
		return ""
	}
	var root any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		if truncated {
			return "The answer is larger than the part a check reads, so its JSON is cut off. Raise the setting probe.http.max_body_kb."
		}
		return "The answer is no JSON, so the checks of its fields cannot be made."
	}
	root = unnumber(root)
	for _, line := range r.ExpectJSON {
		path, want, hasValue := strings.Cut(line, "=")
		path = strings.TrimSpace(path)
		parts, err := splitJSONPath(path)
		if err != nil {
			return "The JSON path of the check is not valid: " + err.Error() + "."
		}
		got, ok := lookupJSON(root, parts)
		if !ok {
			return "The answer has no field " + shorten(path) + "."
		}
		if hasValue && jsonText(got) != strings.TrimSpace(want) {
			return fmt.Sprintf("The field %s is %s, not %s.", shorten(path), shorten(jsonText(got)), shorten(strings.TrimSpace(want)))
		}
	}
	return ""
}

// unnumber turns the json.Number values of a decoded document into float64, so jsonText writes them plainly.
func unnumber(v any) any {
	switch x := v.(type) {
	case json.Number:
		f, _ := x.Float64()
		return f
	case map[string]any:
		for k, e := range x {
			x[k] = unnumber(e)
		}
	case []any:
		for i, e := range x {
			x[i] = unnumber(e)
		}
	}
	return v
}

// checkHeaders judges the headers of an answer against the header assertions: "Name" must be present, "Name: part"
// must contain the part (without regard to case).
func checkHeaders(lines []string, h http.Header) string {
	for _, line := range lines {
		name, part, hasPart := strings.Cut(line, ":")
		name, part = strings.TrimSpace(name), strings.TrimSpace(part)
		values := h.Values(name)
		if len(values) == 0 {
			return "The answer has no header " + shorten(name) + "."
		}
		if !hasPart || part == "" {
			continue
		}
		found := false
		for _, v := range values {
			if strings.Contains(strings.ToLower(v), strings.ToLower(part)) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Sprintf("The header %s is %s, which does not contain %s.", shorten(name), shorten(strings.Join(values, ", ")), shorten(part))
		}
	}
	return ""
}

// shorten cuts a text for a note.
func shorten(s string) string {
	const max = 60
	if len(s) > max {
		return strconv.Quote(s[:max]) + "…"
	}
	return strconv.Quote(s)
}

// snippetOf returns the beginning of a body for an Answer, with the bytes that cannot be shown left out.
func snippetOf(body []byte) string {
	if len(body) > answerSnippetBytes {
		body = body[:answerSnippetBytes]
	}
	var b strings.Builder
	for _, r := range string(body) {
		switch {
		case r == '\n' || r == '\t' || r >= ' ' && r != 0x7f && r != 0xfffd:
			b.WriteRune(r)
		}
	}
	return b.String()
}
