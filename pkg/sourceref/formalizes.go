package sourceref

import (
	"fmt"
	"sort"
	"strings"
)

// FormalizesLocation is where one `specscore:formalizes` directive sits.
type FormalizesLocation struct {
	File string
	Line int
}

// FormalizesEntry is the reverse index row for one REQ or AC: the directive
// locations that formalize it. The declaration names a formal provider
// attaches (the Lean check) are not known to this package, which parses no
// formal language (source-references#req:formalizes-reverse-index).
type FormalizesEntry struct {
	// Target is the canonical typed form of the REQ or AC, the sort and
	// grouping key.
	Target string
	// Display is the concise address printed in listings.
	Display   string
	Locations []FormalizesLocation
}

// FormalizesIndex derives the reverse index of `formalizes` links from a scan:
// for each REQ or AC, the file and line of every directive that formalizes it,
// sorted by target, then file, then line, so the output is stable
// (cli/code/deps#req:formalizes-reverse-index).
// specscore:implements https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#req:formalizes-reverse-index
func FormalizesIndex(result *ScanResult) []FormalizesEntry {
	byTarget := map[string]*FormalizesEntry{}
	for file, links := range result.Formalizes {
		for _, link := range links {
			key := link.Target.CanonicalTyped()
			entry := byTarget[key]
			if entry == nil {
				entry = &FormalizesEntry{Target: key, Display: link.Target.display()}
				byTarget[key] = entry
			}
			entry.Locations = append(entry.Locations, FormalizesLocation{File: file, Line: link.Line})
		}
	}
	entries := make([]FormalizesEntry, 0, len(byTarget))
	for _, entry := range byTarget {
		sort.Slice(entry.Locations, func(i, j int) bool {
			a, b := entry.Locations[i], entry.Locations[j]
			if a.File != b.File {
				return a.File < b.File
			}
			return a.Line < b.Line
		})
		entries = append(entries, *entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Target < entries[j].Target })
	return entries
}

// FormatFormalizesIndex renders the reverse index as a `formalizes:` section,
// or "" when no directive formalizes anything, so a project without formal
// propositions prints exactly what it printed before.
func FormatFormalizesIndex(result *ScanResult) string {
	entries := FormalizesIndex(result)
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("formalizes:\n")
	for _, entry := range entries {
		b.WriteString("  " + entry.Display + "\n")
		for _, loc := range entry.Locations {
			fmt.Fprintf(&b, "    %s:%d\n", loc.File, loc.Line)
		}
	}
	return b.String()
}
