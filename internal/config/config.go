// Package config holds the settings of Smokeping-ng: their defaults, bounds, help texts and validation,
// and loads them from a file, environment variables and the database.
//
// Precedence, lowest to highest: default, configuration file, environment, database.
// All other code reads settings only through Values.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

// EnvPrefix is put in front of the upper-cased setting key to form the environment variable name.
const EnvPrefix = "SPNG_"

// Values gives typed access to the resolved settings. Asking for a key that is not in the registry
// is a programming error and panics.
type Values interface {
	String(key string) string
	Int(key string) int
	Duration(key string) time.Duration
	List(key string) []string
}

// EnvName returns the environment variable that sets the given key, for example SPNG_CHECK_STEP_SECONDS.
func EnvName(key string) string {
	return EnvPrefix + strings.ToUpper(strings.NewReplacer(".", "_").Replace(key))
}

// legacyKeys holds the settings under their former names: the agent was renamed satellite in version @@VERSION@@, and
// the settings paths.test_address and alerts.path_settle_seconds were renamed. A configuration file, an environment variable or a saved
// value under the old name keeps working.
var legacyKeys = map[string]string{
	"agent.offline_after_seconds":  "satellite.offline_after_seconds",
	"agent.poll_seconds":           "satellite.poll_seconds",
	"agent.push_seconds":           "satellite.push_seconds",
	"agent.buffer_hours":           "satellite.buffer_hours",
	"agent.max_clock_skew_seconds": "satellite.max_clock_skew_seconds",
	"agent.max_problem_characters": "satellite.max_problem_characters",
	"agent.download_url":           "satellite.download_url",
	"agent.image":                  "satellite.image",
	"paths.test_address":           "uplink.test_address",
	"alerts.path_settle_seconds":   "alerts.place_settle_seconds",
}

// canonicalKey names the setting a key stands for, also when it is the former name.
func canonicalKey(key string) string {
	if now, ok := legacyKeys[key]; ok {
		return now
	}
	return key
}

var byKey = func() map[string]Setting {
	m := make(map[string]Setting)
	for _, s := range Registry() {
		m[s.Key] = s
	}
	return m
}()

// Lookup returns the setting with the given key.
func Lookup(key string) (Setting, bool) {
	s, ok := byKey[key]
	return s, ok
}

// Validate checks one value against the rules of its setting. The returned error is an *apperr.Error.
func Validate(key, value string) error {
	s, ok := byKey[key]
	if !ok {
		return apperr.New("unknown_setting",
			fmt.Sprintf("There is no setting named %q.", key),
			"Check the spelling. The documentation lists all settings.")
	}
	value = strings.TrimSpace(value)
	if value == "" {
		if s.AllowEmpty {
			return nil
		}
		return apperr.New("invalid_setting",
			fmt.Sprintf("%s must not be empty.", key),
			fmt.Sprintf("Enter a value. The default is %s.", s.Default))
	}
	if s.Kind == KindInt {
		n, err := strconv.Atoi(value)
		if err != nil {
			return apperr.New("invalid_setting",
				fmt.Sprintf("%s must be a whole number, got %q.", key, value),
				fmt.Sprintf("Enter digits only. The default is %s.", s.Default))
		}
		if (s.Min != nil && float64(n) < *s.Min) || (s.Max != nil && float64(n) > *s.Max) {
			return apperr.New("invalid_setting",
				fmt.Sprintf("%s must be between %v and %v, got %d.", key, *s.Min, *s.Max, n),
				fmt.Sprintf("Choose a value in that range. The default is %s.", s.Default))
		}
	}
	if len(s.Options) > 0 {
		found := false
		for _, o := range s.Options {
			if o == value {
				found = true
			}
		}
		if !found {
			return apperr.New("invalid_setting",
				fmt.Sprintf("%s must be one of: %s. Got %q.", key, strings.Join(s.Options, ", "), value), "")
		}
	}
	if s.rule != nil {
		if re := s.rule(value); re != nil {
			return apperr.New("invalid_setting", fmt.Sprintf("%s: %s", key, re.message), re.hint)
		}
	}
	return nil
}

// Load resolves all settings. file is the path of a configuration file (empty for none), getenv reads
// environment variables and db holds values saved in the database (nil for none).
// An invalid value makes Load fail with a message that names the key and where the value came from.
func Load(file string, getenv func(string) string, db map[string]string) (Values, error) {
	resolved := make(map[string]string, len(byKey))
	for key, s := range byKey {
		resolved[key] = s.Default
	}
	apply := func(key, value, source string) error {
		if err := Validate(key, value); err != nil {
			e := err.(*apperr.Error)
			return apperr.New(e.Code, fmt.Sprintf("Invalid value from %s: %s", source, e.Message), e.Hint)
		}
		resolved[key] = strings.TrimSpace(value)
		return nil
	}

	if file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, apperr.New("config_file_unreadable",
				fmt.Sprintf("The configuration file %q could not be read: %v.", file, err),
				"Check the path and the file permissions, or start without a configuration file.")
		}
		for i, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			key, value, found := strings.Cut(line, "=")
			key = canonicalKey(strings.TrimSpace(key))
			value = strings.Trim(strings.TrimSpace(value), `"`)
			if !found {
				return nil, apperr.New("config_file_syntax",
					fmt.Sprintf("Line %d of %q is not of the form key = value.", i+1, file),
					"Write one setting per line as key = value, or start the line with # for a comment.")
			}
			if _, ok := byKey[key]; !ok {
				return nil, apperr.New("unknown_setting",
					fmt.Sprintf("Line %d of %q names an unknown setting %q.", i+1, file, key),
					"Check the spelling. The documentation lists all settings.")
			}
			if err := apply(key, value, fmt.Sprintf("%s line %d", file, i+1)); err != nil {
				return nil, err
			}
		}
	}

	for key := range byKey {
		name := EnvName(key)
		if v := getenv(name); v != "" {
			if err := apply(key, v, "environment variable "+name); err != nil {
				return nil, err
			}
		}
	}
	// the former names of renamed settings; the new name wins when both are set
	for old, key := range legacyKeys {
		name := EnvName(old)
		if v := getenv(name); v != "" && getenv(EnvName(key)) == "" {
			if err := apply(key, v, "environment variable "+name); err != nil {
				return nil, err
			}
		}
	}

	for key, v := range db {
		key = canonicalKey(key)
		if _, ok := byKey[key]; !ok {
			return nil, apperr.New("unknown_setting",
				fmt.Sprintf("The database holds an unknown setting %q.", key),
				"Remove the entry or upgrade Smokeping-ng to the version that knows it.")
		}
		if err := apply(key, v, "the saved settings"); err != nil {
			return nil, err
		}
	}
	return values(resolved), nil
}

type values map[string]string

func (v values) get(key string) string {
	s, ok := v[key]
	if !ok {
		panic("config: unknown setting " + key)
	}
	return s
}

func (v values) String(key string) string { return v.get(key) }

func (v values) Int(key string) int {
	n, err := strconv.Atoi(v.get(key))
	if err != nil {
		panic("config: setting " + key + " is not a number")
	}
	return n
}

func (v values) Duration(key string) time.Duration {
	n := time.Duration(v.Int(key))
	switch byKey[key].Unit {
	case "ms":
		return n * time.Millisecond
	case "s":
		return n * time.Second
	case "min":
		return n * time.Minute
	case "h":
		return n * time.Hour
	case "d":
		return n * 24 * time.Hour
	}
	panic("config: setting " + key + " has no time unit")
}

func (v values) List(key string) []string {
	var out []string
	for _, item := range strings.Split(v.get(key), ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}
