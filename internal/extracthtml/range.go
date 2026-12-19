package extracthtml

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

// RangeHit identifies one numeric occurrence. Text is what extract=text returns.
type RangeHit struct {
	Selector string  `json:"selector"`
	Value    float64 `json:"value"`
	Raw      string  `json:"raw"`
	Text     string  `json:"text"`
}

var numberToken = regexp.MustCompile(`[+−-]?(?:[0-9]+(?:[.,][0-9]+)*|[.,][0-9]+)(?:[eE][+-]?[0-9]+)?`)
var cssName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_-]*$`)

// A decimal point disambiguates thousands grouping from a decimal comma.
var groupedDecimal = regexp.MustCompile(`^[+-]?[0-9]{1,3}(,[0-9]{3})+[.][0-9]+([eE][+-]?[0-9]+)?$`)

// ParseRangeNumber parses both scanned values and user-supplied bounds.
func ParseRangeNumber(raw string) (float64, error) {
	token := strings.ReplaceAll(strings.TrimSpace(raw), "−", "-")
	if groupedDecimal.MatchString(token) {
		token = strings.ReplaceAll(token, ",", "")
	} else {
		token = strings.ReplaceAll(token, ",", ".")
	}
	return strconv.ParseFloat(token, 64)
}

// FindRange scans direct text nodes once, avoiding duplicate ancestor hits.
func FindRange(source string, lo, hi float64) ([]RangeHit, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(source))
	if err != nil {
		return nil, err
	}
	hits := []RangeHit{}
	cache := make(map[*html.Node]RangeHit)
	var scan func(*html.Node) error
	scan = func(n *html.Node) error {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "template", "noscript", "textarea":
				return nil
			}
		}
		if n.Type == html.TextNode {
			for _, raw := range numberToken.FindAllString(n.Data, -1) {
				v, err := ParseRangeNumber(raw)
				if err != nil || v < lo || v > hi {
					continue
				}
				parent := n.Parent
				hit, found := cache[parent]
				if !found {
					sel := uniquePath(doc, parent)
					if sel == "" {
						return fmt.Errorf("cannot build unique selector for <%s>", parent.Data)
					}
					hit = RangeHit{Selector: sel, Text: strings.TrimSpace(doc.Find(sel).Text())}
					cache[parent] = hit
				}
				hit.Value, hit.Raw = v, raw
				hits = append(hits, hit)
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if err := scan(child); err != nil {
				return err
			}
		}
		return nil
	}
	body := doc.Find("body")
	if body.Length() == 0 {
		return hits, nil
	}
	if err := scan(body.Get(0)); err != nil {
		return nil, err
	}
	return hits, nil
}

// Try semantic anchors first. Verify both uniqueness and node identity.
func uniquePath(doc *goquery.Document, target *html.Node) string {
	matches := func(css string) bool {
		s := doc.Find(css)
		return s.Length() == 1 && s.Get(0) == target
	}
	suffix := ""
	for n := target; n != nil && n.Type == html.ElementNode; n = n.Parent {
		tag := n.Data
		if !cssName.MatchString(tag) {
			tag = "*"
		}
		s := goquery.NewDocumentFromNode(n).Selection
		if id, ok := s.Attr("id"); ok && cssName.MatchString(id) && matches("#"+id+suffix) {
			return "#" + id + suffix
		}
		for _, class := range strings.Fields(s.AttrOr("class", "")) {
			if cssName.MatchString(class) && matches(tag+"."+class+suffix) {
				return tag + "." + class + suffix
			}
		}
		if matches(tag + suffix) {
			return tag + suffix
		}
		index := 1
		for p := n.PrevSibling; p != nil; p = p.PrevSibling {
			if p.Type == html.ElementNode {
				index++
			}
		}
		step := fmt.Sprintf("%s:nth-child(%d)%s", tag, index, suffix)
		if matches(step) {
			return step
		}
		suffix = " > " + step
	}
	return ""
}
