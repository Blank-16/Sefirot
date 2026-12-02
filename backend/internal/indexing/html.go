package indexing

import (
	"bytes"
	"sort"
	"strings"
	"unicode"

	nethtml "golang.org/x/net/html"
	"sefirot/internal/database"
)

type DocumentMetadata struct {
	Description string
	Summary     string
	DocType     string
	Tags        []string
	Aliases     []string
	Headings    []database.DocumentHeading
}

func isBlockTag(tag string) bool {
	switch tag {
	case "address", "article", "aside", "blockquote", "br", "dd", "details", "div",
		"dl", "dt", "fieldset", "figcaption", "figure", "footer", "form",
		"h1", "h2", "h3", "h4", "h5", "h6", "header", "hr", "li", "main",
		"nav", "ol", "p", "pre", "section", "summary", "table", "tbody", "td",
		"tfoot", "th", "thead", "title", "tr", "ul":
		return true
	}
	return false
}

func appendPlainSpace(b *strings.Builder) {
	if b.Len() == 0 {
		return
	}
	s := b.String()
	if s[len(s)-1] != ' ' {
		b.WriteByte(' ')
	}
}

func appendNormalizedText(b *strings.Builder, s string) {
	for _, r := range s {
		if unicode.IsSpace(r) {
			appendPlainSpace(b)
		} else {
			b.WriteRune(r)
		}
	}
}

func visibleNodeText(n *nethtml.Node) string {
	var b strings.Builder
	var walk func(*nethtml.Node)
	walk = func(node *nethtml.Node) {
		if node.Type == nethtml.ElementNode {
			tag := strings.ToLower(node.Data)
			if tag == "script" || tag == "style" || tag == "noscript" || tag == "template" {
				return
			}
			if isBlockTag(tag) {
				appendPlainSpace(&b)
			}
		}
		if node.Type == nethtml.TextNode {
			appendNormalizedText(&b, node.Data)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if node.Type == nethtml.ElementNode && isBlockTag(strings.ToLower(node.Data)) {
			appendPlainSpace(&b)
		}
	}
	walk(n)
	return strings.TrimSpace(b.String())
}

func ExtractHTML(raw []byte) (title, plain string, links []string, err error) {
	title, plain, links, _, _, err = ExtractHTMLDetails(raw)
	return
}

func ExtractHTMLDetails(raw []byte) (title, plain string, links []string, relationships []database.DocumentRelationship, metadata DocumentMetadata, err error) {
	root, err := nethtml.Parse(bytes.NewReader(raw))
	if err != nil {
		return "", "", nil, nil, metadata, err
	}
	var plainBuf strings.Builder
	linkSet := map[string]struct{}{}
	relSet := map[string]database.DocumentRelationship{}
	tagSet := map[string]struct{}{}
	var titleText, h1Text strings.Builder
	var inTitle, inH1, h1Done bool
	var walk func(*nethtml.Node)
	walk = func(n *nethtml.Node) {
		var tag string
		if n.Type == nethtml.ElementNode {
			tag = strings.ToLower(n.Data)
			if tag == "script" || tag == "style" || tag == "noscript" || tag == "template" {
				return
			}
			if isBlockTag(tag) {
				appendPlainSpace(&plainBuf)
			}
			if tag == "br" && inH1 {
				h1Text.WriteByte(' ')
			}
			if tag == "title" {
				inTitle = true
			}
			if tag == "h1" && !h1Done {
				inH1 = true
			}
			if len(tag) == 2 && tag[0] == 'h' && tag[1] >= '1' && tag[1] <= '6' {
				if heading := visibleNodeText(n); heading != "" && len(metadata.Headings) < 200 {
					metadata.Headings = append(metadata.Headings, database.DocumentHeading{Level: int(tag[1] - '0'), Text: heading})
				}
			}
			if tag == "meta" {
				var name, content, property string
				for _, a := range n.Attr {
					switch strings.ToLower(a.Key) {
					case "name":
						name = strings.ToLower(strings.TrimSpace(a.Val))
					case "content":
						content = strings.TrimSpace(a.Val)
					case "property":
						property = strings.TrimSpace(a.Val)
					}
				}
				switch name {
				case "description", "vault:summary":
					metadata.Description = content
				case "vault:aliases":
					for _, v := range strings.FieldsFunc(content, func(r rune) bool { return r == ',' || r == ';' }) {
						if v = strings.TrimSpace(v); v != "" {
							metadata.Aliases = append(metadata.Aliases, v)
						}
					}
				case "vault:type":
					metadata.DocType = content
				case "keywords", "vault:tags":
					for _, v := range strings.FieldsFunc(content, func(r rune) bool { return r == ',' || r == ';' }) {
						if v = strings.TrimSpace(v); v != "" {
							tagSet[strings.ToLower(v)] = struct{}{}
						}
					}
				}
				if strings.EqualFold(property, "og:description") && metadata.Description == "" {
					metadata.Description = content
				}
			}
			if tag == "a" {
				var target, relType string
				for _, a := range n.Attr {
					switch strings.ToLower(a.Key) {
					case "data-wikilink":
						target = strings.TrimSpace(a.Val)
					case "data-relation":
						relType = strings.ToLower(strings.TrimSpace(a.Val))
					}
				}
				if target != "" {
					linkSet[target] = struct{}{}
					switch relType {
					case "related-to", "depends-on", "implements", "extends", "contradicts", "references", "parent-of":
					default:
						relType = "related-to"
					}
					relSet[target+"\x00"+relType] = database.DocumentRelationship{Target: target, Type: relType}
				}
			}
		}
		if n.Type == nethtml.TextNode {
			appendNormalizedText(&plainBuf, n.Data)
			if inTitle {
				titleText.WriteString(n.Data)
			}
			if inH1 {
				h1Text.WriteString(n.Data)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type == nethtml.ElementNode {
			if isBlockTag(tag) {
				appendPlainSpace(&plainBuf)
			}
			if tag == "title" {
				inTitle = false
			}
			if tag == "h1" && inH1 {
				inH1 = false
				if strings.TrimSpace(h1Text.String()) != "" {
					h1Done = true
				}
			}
		}
	}
	walk(root)
	title = strings.Join(strings.Fields(titleText.String()), " ")
	if title == "" {
		title = strings.Join(strings.Fields(h1Text.String()), " ")
	}
	if title == "" {
		title = "Untitled"
	}
	links = make([]string, 0, len(linkSet))
	for s := range linkSet {
		links = append(links, s)
	}
	sort.Strings(links)
	relationships = make([]database.DocumentRelationship, 0, len(relSet))
	for _, r := range relSet {
		relationships = append(relationships, r)
	}
	sort.Slice(relationships, func(i, j int) bool {
		if relationships[i].Target == relationships[j].Target {
			return relationships[i].Type < relationships[j].Type
		}
		return relationships[i].Target < relationships[j].Target
	})
	metadata.Tags = make([]string, 0, len(tagSet))
	for tag := range tagSet {
		metadata.Tags = append(metadata.Tags, tag)
	}
	sort.Strings(metadata.Tags)
	plain = strings.TrimSpace(plainBuf.String())
	if metadata.Summary == "" {
		metadata.Summary = metadata.Description
	}
	return title, plain, links, relationships, metadata, nil
}
