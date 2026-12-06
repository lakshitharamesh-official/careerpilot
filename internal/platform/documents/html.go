package documents

import (
	"golang.org/x/net/html"
	stdhtml "html"
	"strings"
)

func HTMLText(content string) string {
	// Greenhouse returns HTML encoded as entities, occasionally nested twice.
	if !strings.Contains(content, "<") {
		decoded := stdhtml.UnescapeString(content)
		if strings.Contains(decoded, "<") {
			content = decoded
		} else if decoded != content {
			content = stdhtml.UnescapeString(decoded)
		}
	}
	tokenizer := html.NewTokenizer(strings.NewReader(content))
	var text strings.Builder
	var ignored string
	for {
		switch tokenizer.Next() {
		case html.ErrorToken:
			lines := strings.Split(text.String(), "\n")
			var paragraphs []string
			for _, line := range lines {
				if line = strings.Join(strings.Fields(strings.ReplaceAll(line, "\x00", "")), " "); line != "" {
					paragraphs = append(paragraphs, line)
				}
			}
			return strings.Join(paragraphs, "\n")
		case html.TextToken:
			if ignored == "" {
				text.Write(tokenizer.Text())
			}
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			token := tokenizer.Token()
			if ignored != "" {
				if token.Type == html.EndTagToken && token.Data == ignored {
					ignored = ""
				}
				continue
			}
			switch token.Data {
			case "script", "style":
				if token.Type == html.StartTagToken {
					ignored = token.Data
				}
			case "p", "div", "ul", "ol", "br", "h1", "h2", "h3", "h4", "h5", "h6", "section":
				text.WriteByte('\n')
			case "li":
				text.WriteByte('\n')
				if token.Type == html.StartTagToken {
					text.WriteString("• ")
				}
			}
		}
	}
}
