package skillmention

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Pattern captures a complete skill mention, excluding its surrounding punctuation.
func Pattern(name string) *regexp.Regexp {
	const boundary = `[^\p{L}\p{N}_+#]`
	name = strings.Join(strings.Fields(name), " ")
	expression := regexp.QuoteMeta(name)
	switch strings.ToLower(name) {
	case "go", "golang":
		expression = `(?:Go|(?i:Golang))`
	default:
		if utf8.RuneCountInString(name) > 2 {
			expression = "(?i:" + expression + ")"
		}
	}
	return regexp.MustCompile("(^|" + boundary + ")(" + expression + ")(" + boundary + "|$)")
}
