// Package importer reads lists of hosts for a bulk import: plain lists (one host per line, optionally with a name and
// a folder) and the Targets section of a SmokePing configuration. It only reads and checks; creating the folders and
// hosts is up to the caller.
package importer

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/detect"
)

// Formats the importer reads. Auto looks at the text and chooses.
const (
	FormatAuto      = "auto"
	FormatList      = "list"
	FormatSmokePing = "smokeping"
)

// Issue levels.
const (
	LevelError   = "error"   // the line cannot be imported
	LevelWarning = "warning" // the line is imported, or left out on purpose, with a remark
)

const maxNameLength = 200

// Options come from the settings of the server.
type Options struct {
	// MaxEntries is the most hosts one import may hold (setting import.max_entries).
	MaxEntries int
	// PingProbes names the SmokePing probes that measure like a ping (setting import.smokeping_ping_probes).
	PingProbes []string
	// AllowedNetworks is the setting target.allowed_networks; IP addresses outside are refused.
	AllowedNetworks []string
}

// Entry is one host to create: below the folders in Path, with a name and an address (a normalized host name or IP).
type Entry struct {
	Line    int      `json:"line"`
	Path    []string `json:"path"`
	Name    string   `json:"name"`
	Address string   `json:"address"`
}

// Issue is a remark about a line of the text.
type Issue struct {
	Line  int    `json:"line"`
	Level string `json:"level"`
	Text  string `json:"text"`
}

// Result is what was read: the format that was used, the hosts, remarks about lines and general notes.
type Result struct {
	Format  string   `json:"format"`
	Entries []Entry  `json:"entries"`
	Issues  []Issue  `json:"issues"`
	Notes   []string `json:"notes"`
}

var (
	sectionLine   = regexp.MustCompile(`^\s*\*{3}\s*\w+\s*\*{3}\s*$`)
	smokepingNode = regexp.MustCompile(`^\s*\++\s+\S`)
)

// DetectFormat tells a SmokePing configuration from a plain list.
func DetectFormat(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if sectionLine.MatchString(line) || smokepingNode.MatchString(line) {
			return FormatSmokePing
		}
	}
	return FormatList
}

// Parse reads text in the given format ("" or auto chooses).
func Parse(text, format string, o Options) (Result, error) {
	if strings.TrimSpace(text) == "" {
		return Result{}, apperr.New("import_empty", "There is nothing to import: the text is empty.",
			"Paste a list of hosts, one per line, or the Targets section of a SmokePing configuration.")
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	if format == "" || format == FormatAuto {
		format = DetectFormat(text)
	}
	var res Result
	switch format {
	case FormatList:
		res = parseList(text)
	case FormatSmokePing:
		res = parseSmokePing(text, o)
	default:
		return Result{}, apperr.New("invalid_import_format", fmt.Sprintf("The format %q is unknown.", format), "Use auto, list or smokeping.")
	}
	res.Format = format
	checkEntries(&res, o)
	if res.Entries == nil {
		res.Entries = []Entry{}
	}
	if res.Issues == nil {
		res.Issues = []Issue{}
	}
	if res.Notes == nil {
		res.Notes = []string{}
	}
	if o.MaxEntries > 0 && len(res.Entries) > o.MaxEntries {
		return Result{}, apperr.New("too_many_entries",
			fmt.Sprintf("The text holds %d hosts; one import may hold at most %d.", len(res.Entries), o.MaxEntries),
			"Split the list into several imports, or raise the setting import.max_entries.")
	}
	return res, nil
}

// checkEntries applies the rules every format shares: names that fit, hosts inside the allowed networks and names that
// occur once per folder. Entries that break a rule are dropped and reported.
func checkEntries(res *Result, o Options) {
	seen := map[string]int{}
	kept := res.Entries[:0:0]
	for _, e := range res.Entries {
		if msg := nameProblem(e); msg != "" {
			res.Issues = append(res.Issues, Issue{Line: e.Line, Level: LevelError, Text: msg})
			continue
		}
		ok, err := detect.AddressAllowed(e.Address, o.AllowedNetworks)
		if err != nil {
			res.Issues = append(res.Issues, Issue{Line: e.Line, Level: LevelError, Text: err.Error()})
			continue
		}
		if !ok {
			res.Issues = append(res.Issues, Issue{Line: e.Line, Level: LevelError,
				Text: fmt.Sprintf("%s lies outside the networks Smokeping-ng may monitor. An administrator can allow the network in the setting target.allowed_networks.", e.Address)})
			continue
		}
		key := strings.ToLower(strings.Join(append(append([]string{}, e.Path...), e.Name), "\x00"))
		if first, dup := seen[key]; dup {
			res.Issues = append(res.Issues, Issue{Line: e.Line, Level: LevelError,
				Text: fmt.Sprintf("The name %q is used twice in the folder %q (first in line %d). Give one of them another name.", e.Name, folderText(e.Path), first)})
			continue
		}
		seen[key] = e.Line
		kept = append(kept, e)
	}
	res.Entries = kept
}

func nameProblem(e Entry) string {
	for _, part := range append(append([]string{}, e.Path...), e.Name) {
		if strings.TrimSpace(part) == "" {
			return "A folder or host name is empty. Fill in the name."
		}
		if len([]rune(part)) > maxNameLength {
			return fmt.Sprintf("The name %q is longer than %d characters. Use a shorter name.", string([]rune(part)[:20])+"…", maxNameLength)
		}
	}
	return ""
}

func folderText(path []string) string {
	if len(path) == 0 {
		return "top level"
	}
	return strings.Join(path, " / ")
}

// ---- plain lists ----

// parseList reads one host per line. With two columns the first is the name, with three the first is the folder
// (levels separated by "/"), then name and address. Columns are separated by tab, semicolon or comma. Empty lines and
// lines starting with # are skipped, and so is a header line whose last column reads "address" or "host".
func parseList(text string) Result {
	var res Result
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		lineNo := i + 1
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := splitColumns(line)
		last := strings.ToLower(fields[len(fields)-1])
		if len(res.Entries) == 0 && len(res.Issues) == 0 && (last == "address" || last == "host") {
			continue // header line
		}
		if len(fields) > 3 {
			res.Issues = append(res.Issues, Issue{Line: lineNo, Level: LevelError,
				Text: fmt.Sprintf("The line has %d columns; at most 3 are read (folder, name, address). Remove the extra columns.", len(fields))})
			continue
		}
		address, err := detect.Normalize(fields[len(fields)-1])
		if err != nil {
			res.Issues = append(res.Issues, Issue{Line: lineNo, Level: LevelError, Text: err.Error()})
			continue
		}
		e := Entry{Line: lineNo, Name: address, Address: address}
		switch len(fields) {
		case 2:
			e.Name = fields[0]
		case 3:
			e.Path = splitPath(fields[0])
			e.Name = fields[1]
		}
		res.Entries = append(res.Entries, e)
	}
	return res
}

// splitColumns cuts a line at tabs, else at semicolons, else at commas; every column is trimmed.
func splitColumns(line string) []string {
	sep := ""
	for _, c := range []string{"\t", ";", ","} {
		if strings.Contains(line, c) {
			sep = c
			break
		}
	}
	if sep == "" {
		return []string{line}
	}
	parts := strings.Split(line, sep)
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// splitPath turns "Offices / Berlin" into its levels and drops empty ones.
func splitPath(text string) []string {
	var out []string
	for _, p := range strings.Split(text, "/") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
