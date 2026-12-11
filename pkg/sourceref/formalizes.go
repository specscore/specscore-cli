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
	// Target is the identity of the REQ or AC the row is about, the grouping
	// key.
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
//
// Links that name the same REQ or AC share a row however they are spelled.
// keyOf maps a directive's file and target to the identity of what it names
// (LocalResolver.TargetKey); nil keys by the target's canonical form.
func FormalizesIndex(result *ScanResult, keyOf func(file string, ref *Reference) string) []FormalizesEntry {
	byTarget := map[string]*FormalizesEntry{}
	for file, links := range result.Formalizes {
		for _, link := range links {
			target := *link.Target
			target.Fragment = normalizeTypedFragment(target.Fragment)
			key := link.Target.CanonicalTyped()
			if keyOf != nil {
				key = keyOf(file, link.Target)
			}
			entry := byTarget[key]
			if entry == nil {
				entry = &FormalizesEntry{Target: key, Display: target.display()}
				byTarget[key] = entry
			} else if display := target.display(); display < entry.Display {
				// The row is labelled by its least spelling, so it does not
				// depend on map order.
				entry.Display = display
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
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Display != entries[j].Display {
			return entries[i].Display < entries[j].Display
		}
		return entries[i].Target < entries[j].Target
	})
	return entries
}

// FormatFormalizesIndex renders the reverse index as a `formalizes:` section,
// or "" when no directive formalizes anything, so a project without formal
// propositions prints exactly what it printed before.
func FormatFormalizesIndex(result *ScanResult, keyOf func(file string, ref *Reference) string) string {
	entries := FormalizesIndex(result, keyOf)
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
