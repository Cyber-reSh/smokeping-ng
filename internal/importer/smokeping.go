package importer

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/brightcolor/smokeping-ng/internal/detect"
)

var (
	headingLine = regexp.MustCompile(`^(\++)\s+(\S.*)$`)
	sectionName = regexp.MustCompile(`^\*{3}\s*(\w+)\s*\*{3}$`)
	assignment  = regexp.MustCompile(`^([A-Za-z_][\w-]*)\s*=\s*(.*)$`)
)

// node is one section of the Targets tree of a SmokePing configuration.
type node struct {
	line     int
	level    int
	name     string
	menu     string
	host     string
	hostLine int
	probe    string
	parent   *node
	children []*node
}

// label is the text the menu of SmokePing shows: the menu setting, else the section name.
func (n *node) label() string {
	if n.menu != "" {
		return n.menu
	}
	return n.name
}

// inheritedProbe is the probe of the node or, when it has none, of the closest section above.
func (n *node) inheritedProbe() string {
	for cur := n; cur != nil; cur = cur.parent {
		if cur.probe != "" {
			return cur.probe
		}
	}
	return ""
}

// parseSmokePing reads the Targets section of a SmokePing configuration: sections with + are folders or, with a host
// setting, hosts. The menu setting is the display name. Hosts measured by another probe than a ping are left out with
// a remark.
func parseSmokePing(text string, o Options) Result {
	var res Result
	root := &node{}
	cur := root
	section := "" // the *** section *** the lines belong to; text before the first heading counts as Targets
	step, pings := "", ""

	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		lineNo := i + 1
		line := strings.TrimSpace(lines[i])
		// A trailing backslash continues the line.
		for strings.HasSuffix(line, "\\") && i+1 < len(lines) {
			i++
			line = strings.TrimSpace(strings.TrimSuffix(line, "\\")) + " " + strings.TrimSpace(lines[i])
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if m := sectionName.FindStringSubmatch(line); m != nil {
			section = strings.ToLower(m[1])
			continue
		}
		switch section {
		case "database":
			if m := assignment.FindStringSubmatch(line); m != nil {
				switch strings.ToLower(m[1]) {
				case "step":
					step = strings.TrimSpace(m[2])
				case "pings":
					pings = strings.TrimSpace(m[2])
				}
			}
			continue
		case "", "targets":
		default:
			continue
		}

		if m := headingLine.FindStringSubmatch(line); m != nil {
			level := len(m[1])
			n := &node{line: lineNo, level: level, name: strings.TrimSpace(m[2])}
			for cur.level >= level && cur.parent != nil {
				cur = cur.parent
			}
			if level > cur.level+1 {
				res.Issues = append(res.Issues, Issue{Line: lineNo, Level: LevelWarning,
					Text: fmt.Sprintf("The section %q skips a level (%d plus signs below %d); it is placed directly below its parent.", n.name, level, cur.level)})
			}
			n.parent = cur
			cur.children = append(cur.children, n)
			cur = n
			continue
		}
		if m := assignment.FindStringSubmatch(line); m != nil {
			value := strings.TrimSpace(m[2])
			switch strings.ToLower(m[1]) {
			case "menu":
				cur.menu = value
			case "host":
				cur.host, cur.hostLine = value, lineNo
			case "probe":
				cur.probe = value
			}
		}
	}

	var walk func(n *node, path []string)
	walk = func(n *node, path []string) {
		for _, c := range n.children {
			if c.host == "" {
				walk(c, append(append([]string{}, path...), c.label()))
				continue
			}
			if len(c.children) > 0 {
				res.Issues = append(res.Issues, Issue{Line: c.line, Level: LevelWarning,
					Text: fmt.Sprintf("%q has a host and sub-sections. The sub-sections are left out; give them a section without host to import them.", c.label())})
			}
			if probe := c.inheritedProbe(); probe != "" && !isPingProbe(probe, o.PingProbes) {
				res.Issues = append(res.Issues, Issue{Line: c.line, Level: LevelWarning,
					Text: fmt.Sprintf("%q is measured with the probe %s, which Smokeping-ng cannot run yet. The host is left out.", c.label(), probe)})
				continue
			}
			if strings.HasPrefix(c.host, "/") || strings.ContainsAny(c.host, " \t") {
				res.Issues = append(res.Issues, Issue{Line: c.hostLine, Level: LevelWarning,
					Text: fmt.Sprintf("%q combines several targets in its host setting (%s). Add the hosts one by one.", c.label(), c.host)})
				continue
			}
			address, err := detect.Normalize(c.host)
			if err != nil {
				res.Issues = append(res.Issues, Issue{Line: c.hostLine, Level: LevelError, Text: err.Error()})
				continue
			}
			res.Entries = append(res.Entries, Entry{Line: c.hostLine, Path: append([]string{}, path...), Name: c.label(), Address: address})
		}
	}
	walk(root, nil)

	if step != "" || pings != "" {
		res.Notes = append(res.Notes, fmt.Sprintf("SmokePing measured with step %s s and %s pings per round. Imported hosts use the settings of this server instead (check.step_seconds and probe.icmp.count).", orDash(step), orDash(pings)))
	}
	return res
}

func orDash(s string) string {
	if s == "" {
		return "–"
	}
	return s
}

// isPingProbe reports whether a SmokePing probe is one of the ping probes of the setting (case-insensitive).
func isPingProbe(probe string, pingProbes []string) bool {
	for _, p := range pingProbes {
		if strings.EqualFold(strings.TrimSpace(p), probe) {
			return true
		}
	}
	return false
}
