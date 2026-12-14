// Copyright (c) 2019-2021, Sylabs Inc. All rights reserved.
// This software is licensed under a 3-clause BSD license. Please consult the
// LICENSE.md file distributed with the sources of this project regarding your
// rights to use or distribute this software.

package apptainer

import (
	"fmt"
	"regexp"
	"strings"
)

// BindOption represents a bind option with its associated
// value if any.
type BindOption struct {
	Value string `json:"value,omitempty"`
}

const (
	flagOption  = true
	valueOption = false
)

// bindOptions is a map of option strings valid in bind specifications.
// If true, the option is a flag. If false, the option takes a value.
var bindOptions = map[string]bool{
	"ro":          flagOption,
	"rw":          flagOption,
	"image-src":   valueOption,
	"id":          valueOption,
	"archive-src": valueOption,
}

// BindPath stores a parsed bind path specification. Source and Destination
// paths are required.
type BindPath struct {
	Source      string                 `json:"source"`
	Destination string                 `json:"destination"`
	Options     map[string]*BindOption `json:"options"`
}

// ImageSrc returns the value of the option image-src for a BindPath, or an
// empty string if the option wasn't set.
func (b *BindPath) ImageSrc() string {
	if b.Options != nil && b.Options["image-src"] != nil {
		src := b.Options["image-src"].Value
		if src == "" {
			return "/"
		}
		return src
	}
	return ""
}

// ID returns the value of the option id for a BindPath, or an empty string if
// the option wasn't set.
func (b *BindPath) ID() string {
	if b.Options != nil && b.Options["id"] != nil {
		return b.Options["id"].Value
	}
	return ""
}

// ArchiveSrc returns the value of the option archive-src for a BindPath, or an
// empty string if the option wasn't set.
func (b *BindPath) ArchiveSrc() string {
	if b.Options != nil && b.Options["archive-src"] != nil {
		src := b.Options["archive-src"].Value
		if src == "" {
			return "/"
		}
		return src
	}
	return ""
}

// Readonly returns true if the ro option was set for a BindPath.
func (b *BindPath) Readonly() bool {
	return b.Options != nil && b.Options["ro"] != nil
}

// ParseBindPath parses a an array of strings each specifying one or
// more (comma separated) bind paths in src[:dst[:options]] format, and
// returns all encountered bind paths as a slice. Options may be simple
// flags, e.g. 'rw', or take a value, e.g. 'id=2'. A comma or colon that
// is part of a path is escaped with a backslash.
func ParseBindPath(paths []string) ([]BindPath, error) {
	var binds []BindPath

	// there is a better regular expression to handle
	// that directly without all the logic below ...
	// we need to parse various syntax:
	// source1
	// source1:destination1
	// source1:destination1:option1
	// source1:destination1:option1,option2
	// source1,source2
	// source1:destination1:option1,source2
	//
	// An escaped comma or colon does not end a field.
	re := regexp.MustCompile(`(?:\\[,:]|[^,:])+:?`)

	// with the regex above we get string array:
	// - source1 -> [source1]
	// - source1:destination1 -> [source1:, destination1]
	// - source1:destination1:option1 -> [source1:, destination1:, option1]
	// - source1:destination1:option1,option2 -> [source1:, destination1:, option1, option2]

	for _, path := range paths {
		bind := ""
		elem := 0

		for _, m := range re.FindAllString(path, -1) {
			// newBindPath unescapes, once the fields and options are split
			s := strings.TrimSpace(m)

			isOption := false

			for option, flag := range bindOptions {
				if flag {
					if s == option {
						isOption = true
						break
					}
				} else {
					if strings.HasPrefix(s, option+"=") {
						isOption = true
						break
					}
				}
			}

			if elem == 2 && !isOption {
				// if the bind variable ends with a colon, add the remaining
				// string to it and parse it as an option in newBindPath to
				// catch invalid options
				if endsWithColon(bind) {
					bind += s
				}
				bp, err := newBindPath(bind)
				if err != nil {
					return nil, fmt.Errorf("while getting bind path: %s", err)
				}
				binds = append(binds, bp)
				elem = 0
				bind = ""
			}

			if elem == 0 && bind == "" {
				bind = s
			}

			isColon := endsWithColon(bind)

			// options are taken only if the bind has a source
			// and a destination
			if elem == 2 && isOption {
				if !isColon {
					bind += ","
				}
				bind += s
				continue
			} else if elem > 2 {
				return nil, fmt.Errorf("wrong bind syntax: %s", bind)
			}

			if bind != "" {
				if isColon {
					if elem > 0 {
						bind += s
					}
					elem++
					continue
				}
				bp, err := newBindPath(bind)
				if err != nil {
					return nil, fmt.Errorf("while getting bind path: %s", err)
				}
				binds = append(binds, bp)
				elem = 0
				bind = ""
				continue
			}
			// new bind path
			bind = s
			elem++
		}

		if bind != "" {
			bp, err := newBindPath(bind)
			if err != nil {
				return nil, fmt.Errorf("while getting bind path: %s", err)
			}
			binds = append(binds, bp)
		}
	}

	return binds, nil
}

// endsWithColon reports whether str ends with a colon that is not escaped.
func endsWithColon(str string) bool {
	return strings.HasSuffix(str, ":") && !strings.HasSuffix(str, `\:`)
}

func splitBy(str string, sep byte) []string {
	re := regexp.MustCompile(fmt.Sprintf(`(?m)([^\\]%c)`, sep))
	indexes := re.FindAllStringIndex(str, -1)

	list := make([]string, 0, len(indexes)+1)

	cursor := 0

	for i, index := range indexes {
		list = append(list, str[cursor:index[1]-1])
		cursor = index[1]
		if len(indexes)-1 == i {
			return append(list, str[cursor:])
		}
	}

	return append(list, str)
}

// splitOptions splits str on the commas that are not escaped.
func splitOptions(str string) []string {
	var list []string
	start := 0

	for i := range len(str) {
		if str[i] == ',' && (i == 0 || str[i-1] != '\\') {
			list = append(list, str[start:i])
			start = i + 1
		}
	}

	return append(list, str[start:])
}

// newBindPath returns BindPath record based on the provided bind
// string argument and ensures that the options are valid.
func newBindPath(bind string) (BindPath, error) {
	var bp BindPath

	splitted := splitBy(bind, ':')

	// a correct bind path should have 3 parts at most
	if len(splitted) > 3 {
		return bp, fmt.Errorf(
			"bad bind syntax %q: should be %s:%s:%s",
			bind, splitted[0], splitted[1], splitted[2],
		)
	}

	unescape := strings.NewReplacer(`\:`, ":", `\,`, ",")

	bp.Source = unescape.Replace(splitted[0])
	if bp.Source == "" {
		return bp, fmt.Errorf("empty bind source for bind path %q", bind)
	}

	bp.Destination = bp.Source

	if len(splitted) > 1 {
		bp.Destination = unescape.Replace(splitted[1])
	}

	if len(splitted) > 2 {
		bp.Options = make(map[string]*BindOption)

		for _, value := range splitOptions(splitted[2]) {
			value = unescape.Replace(value)
			valid := false
			for optName, isFlag := range bindOptions {
				if isFlag && optName == value {
					bp.Options[optName] = &BindOption{}
					valid = true
					break
				} else if strings.HasPrefix(value, optName+"=") {
					bp.Options[optName] = &BindOption{Value: value[len(optName+"="):]}
					valid = true
					break
				}
			}
			if !valid {
				return bp, fmt.Errorf("%s is not a valid bind option", value)
			}
		}
	}

	return bp, nil
}
