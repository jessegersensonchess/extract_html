package extracthtml

import (
	"fmt"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

// TextHit includes the unnormalized, trimmed value produced by extract=text.
type TextHit struct {
	Selector string `json:"selector"`
	Text     string `json:"text"`
}

func normalizeSnippet(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// FindText returns each innermost matching element once, in document order.
func FindText(source, snippet string) ([]TextHit, error) {
	needle := normalizeSnippet(snippet)
	if needle == "" {
		return nil, fmt.Errorf("empty text snippet")
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(source))
	if err != nil {
		return nil, err
	}
	hits := []TextHit{}
	body := doc.Find("body")
	if body.Length() == 0 {
		return hits, nil
	}

	// Each subtree occupies a contiguous span in the accumulated DOM text.
	var content strings.Builder
	var visit func(*html.Node) error
	visit = func(n *html.Node) error {
		if n.Type == html.TextNode {
			content.WriteString(n.Data)
			return nil
		}
		if n.Type != html.ElementNode {
			return nil
		}
		switch n.Data {
		case "script", "style", "template", "noscript", "textarea":
			return nil
		case "br":
			content.WriteByte(' ')
			return nil
		}
		start, previous := content.Len(), len(hits)
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if err := visit(child); err != nil {
				return err
			}
		}
		if len(hits) != previous || !strings.Contains(normalizeSnippet(content.String()[start:]), needle) {
			return nil
		}
		selector := uniquePath(doc, n)
		if selector == "" {
			return fmt.Errorf("cannot build unique selector for <%s>", n.Data)
		}
		hits = append(hits, TextHit{Selector: selector, Text: strings.TrimSpace(doc.Find(selector).Text())})
		return nil
	}
	if err := visit(body.Get(0)); err != nil {
		return nil, err
	}
	return hits, nil
}
