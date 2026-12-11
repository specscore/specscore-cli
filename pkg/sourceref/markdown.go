package sourceref

import (
	"strings"

	"github.com/specscore/specscore-cli/pkg/feature"
)

// ScanMarkdownLines calls fn for each line of content, without its line
// ending, with whether the line is live: outside fenced code and HTML
// comments, and itself neither a fence delimiter nor a line holding a comment
// opener. Only a live line can be a heading. Anchor validation and every
// reader of a heading's section share this one scanner, so they never
// disagree on where a heading is. It stops when fn returns false.
//
// A fence is three or more backticks or tildes, not indented as code (four
// columns), and a backtick fence's info string has no backtick (CommonMark):
// "```x``` text" is an inline code span, not a fence. A fence closes at a
// line, not indented as code, of the same marker at least as long and nothing
// else. A line containing "<!--" is not live and opens a comment unless "-->"
// follows the opener on the same line; a comment closes at the line holding
// "-->".
func ScanMarkdownLines(content string, fn func(line string, live bool) bool) {
	var fence byte
	fenceLength := 0
	inComment := false
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSuffix(line, "\r")
		trimmed := strings.TrimSpace(line)
		live := false
		switch {
		case fence != 0:
			if marker, length := fenceMarker(trimmed); marker == fence && length >= fenceLength &&
				strings.TrimSpace(trimmed[length:]) == "" && !feature.IsIndentedCodeLine(line) {
				fence, fenceLength = 0, 0
			}
		case inComment:
			inComment = !strings.Contains(trimmed, "-->")
		case strings.Contains(trimmed, "<!--"):
			inComment = !strings.Contains(trimmed[strings.Index(trimmed, "<!--")+4:], "-->")
		default:
			if marker, length := openingFence(line, trimmed); marker != 0 {
				fence, fenceLength = marker, length
			} else {
				live = true
			}
		}
		if !fn(line, live) {
			return
		}
	}
}

// openingFence returns the marker and length of a fence line opens, or 0.
func openingFence(line, trimmed string) (byte, int) {
	marker, length := fenceMarker(trimmed)
	if marker == 0 || feature.IsIndentedCodeLine(line) || (marker == '`' && strings.Contains(trimmed[length:], "`")) {
		return 0, 0
	}
	return marker, length
}
