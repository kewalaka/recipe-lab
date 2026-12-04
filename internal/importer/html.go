package importer

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// ParsedHTML holds the structured JSON-LD recipe data (when present),
// cleaned readable text fallback, page title, and candidate hero image URL.
type ParsedHTML struct {
	Title             string
	JSONLD            string
	ReadableText      string
	CandidateImageURL string
}

// ParseHTML parses an HTML document using golang.org/x/net/html (handling
// unquoted attributes like <script type=application/ld+json>), extracts any
// schema.org/Recipe JSON-LD object (flattening @graph and nested arrays),
// extracts a candidate hero image URL from JSON-LD or OpenGraph meta tags,
// and builds a cleaned readable-text representation of the page.
func ParseHTML(r io.Reader, baseURL string) (ParsedHTML, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return ParsedHTML{}, err
	}

	var (
		pageTitle      string
		ogTitle        string
		ogImage        string
		twitterImage   string
		jsonLDBlocks   []string
		recipeNodes    []map[string]any
		recipeImageURL string
	)

	var walkMeta func(*html.Node)
	walkMeta = func(n *html.Node) {
		if n.Type == html.ElementNode {
			tag := strings.ToLower(n.Data)
			switch tag {
			case "title":
				if pageTitle == "" {
					pageTitle = strings.TrimSpace(nodeTextContent(n))
				}
			case "meta":
				prop := strings.ToLower(strings.TrimSpace(getAttr(n, "property")))
				name := strings.ToLower(strings.TrimSpace(getAttr(n, "name")))
				content := strings.TrimSpace(getAttr(n, "content"))
				if content != "" {
					switch {
					case prop == "og:title" && ogTitle == "":
						ogTitle = content
					case (prop == "og:image" || prop == "og:image:url" || name == "og:image") && ogImage == "":
						ogImage = content
					case (name == "twitter:image" || prop == "twitter:image") && twitterImage == "":
						twitterImage = content
					}
				}
			case "script":
				scriptType := strings.ToLower(strings.TrimSpace(getAttr(n, "type")))
				if idx := strings.IndexByte(scriptType, ';'); idx >= 0 {
					scriptType = strings.TrimSpace(scriptType[:idx])
				}
				if scriptType == "application/ld+json" {
					raw := strings.TrimSpace(nodeRawText(n))
					if raw != "" {
						jsonLDBlocks = append(jsonLDBlocks, raw)
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walkMeta(c)
		}
	}
	walkMeta(doc)

	for _, rawBlock := range jsonLDBlocks {
		cleaned := cleanJSONLDBlock(rawBlock)
		var parsed any
		if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
			continue
		}
		found := findRecipeNodes(parsed)
		for _, rn := range found {
			recipeNodes = append(recipeNodes, rn)
			if recipeImageURL == "" {
				recipeImageURL = extractImageFromRecipeJSONLD(rn)
			}
		}
	}

	var jsonLDString string
	if len(recipeNodes) == 1 {
		if b, err := json.MarshalIndent(recipeNodes[0], "", "  "); err == nil {
			jsonLDString = string(b)
		}
	} else if len(recipeNodes) > 1 {
		if b, err := json.MarshalIndent(recipeNodes, "", "  "); err == nil {
			jsonLDString = string(b)
		}
	}

	title := pageTitle
	if title == "" {
		title = ogTitle
	}
	if len(recipeNodes) > 0 {
		if name, ok := recipeNodes[0]["name"].(string); ok && strings.TrimSpace(name) != "" {
			title = strings.TrimSpace(name)
		}
	}

	candidateImg := recipeImageURL
	if candidateImg == "" {
		candidateImg = ogImage
	}
	if candidateImg == "" {
		candidateImg = twitterImage
	}
	candidateImg = resolveHTTPURL(baseURL, candidateImg)

	readable := extractReadableText(doc)

	return ParsedHTML{
		Title:             title,
		JSONLD:            jsonLDString,
		ReadableText:      readable,
		CandidateImageURL: candidateImg,
	}, nil
}

func getAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return true
		}
	}
	return false
}

func nodeTextContent(n *html.Node) string {
	var buf strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			buf.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return buf.String()
}

func nodeRawText(n *html.Node) string {
	var buf strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			buf.WriteString(c.Data)
		}
	}
	return buf.String()
}

func cleanJSONLDBlock(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "<!--")
	s = strings.TrimSuffix(s, "-->")
	s = strings.TrimPrefix(s, "//<![CDATA[")
	s = strings.TrimSuffix(s, "//]]>")
	s = strings.TrimPrefix(s, "<![CDATA[")
	s = strings.TrimSuffix(s, "]]>")
	return strings.TrimSpace(s)
}

func findRecipeNodes(v any) []map[string]any {
	var results []map[string]any
	var visit func(any)
	visit = func(node any) {
		switch val := node.(type) {
		case []any:
			for _, item := range val {
				visit(item)
			}
		case map[string]any:
			if isRecipeType(val["@type"]) || isRecipeType(val["type"]) {
				results = append(results, val)
				return
			}
			// Flatten @graph or mainEntity / itemListElement containers.
			for _, key := range []string{"@graph", "mainEntity", "mainEntityOfPage", "hasPart"} {
				if sub, ok := val[key]; ok {
					visit(sub)
				}
			}
		}
	}
	visit(v)
	return results
}

func isRecipeType(t any) bool {
	switch v := t.(type) {
	case string:
		return matchesRecipeTypeName(v)
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && matchesRecipeTypeName(s) {
				return true
			}
		}
	}
	return false
}

func matchesRecipeTypeName(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	return s == "recipe" ||
		s == "http://schema.org/recipe" ||
		s == "https://schema.org/recipe" ||
		strings.HasSuffix(s, ":recipe") ||
		strings.HasSuffix(s, "/recipe")
}

func extractImageFromRecipeJSONLD(recipe map[string]any) string {
	img, ok := recipe["image"]
	if !ok || img == nil {
		img = recipe["thumbnailUrl"]
	}
	return firstImageURL(img)
}

func firstImageURL(v any) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case []any:
		for _, item := range val {
			if u := firstImageURL(item); u != "" {
				return u
			}
		}
	case map[string]any:
		for _, key := range []string{"url", "contentUrl", "@id"} {
			if s, ok := val[key].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func resolveHTTPURL(baseURL, candidate string) string {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return ""
	}
	u, err := url.Parse(candidate)
	if err != nil {
		return ""
	}
	if baseURL != "" && !u.IsAbs() {
		if base, err := url.Parse(baseURL); err == nil {
			u = base.ResolveReference(u)
		}
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return ""
	}
	return u.String()
}

var skippedReadableElements = map[string]bool{
	"head":     true,
	"title":    true,
	"script":   true,
	"style":    true,
	"noscript": true,
	"svg":      true,
	"iframe":   true,
	"nav":      true,
	"footer":   true,
	"aside":    true,
	"form":     true,
	"button":   true,
	"input":    true,
	"select":   true,
	"textarea": true,
	"canvas":   true,
	"audio":    true,
	"video":    true,
}

var blockReadableElements = map[string]bool{
	"p":          true,
	"div":        true,
	"section":    true,
	"article":    true,
	"main":       true,
	"header":     true,
	"blockquote": true,
	"pre":        true,
	"ul":         true,
	"ol":         true,
	"li":         true,
	"dl":         true,
	"dt":         true,
	"dd":         true,
	"table":      true,
	"tr":         true,
	"h1":         true,
	"h2":         true,
	"h3":         true,
	"h4":         true,
	"h5":         true,
	"h6":         true,
	"figcaption": true,
}

func isHiddenElement(n *html.Node) bool {
	return hasAttr(n, "hidden") || strings.EqualFold(getAttr(n, "aria-hidden"), "true")
}

func selectReadableRoot(doc *html.Node) *html.Node {
	var (
		recipeMicrodata *html.Node
		articleNode     *html.Node
		mainNode        *html.Node
		bodyNode        *html.Node
	)
	var find func(*html.Node)
	find = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if isHiddenElement(n) {
				return
			}
			tag := strings.ToLower(n.Data)
			if skippedReadableElements[tag] {
				return
			}
			itemType := strings.ToLower(getAttr(n, "itemtype"))
			if recipeMicrodata == nil && strings.Contains(itemType, "schema.org/recipe") {
				recipeMicrodata = n
			}
			if articleNode == nil && tag == "article" {
				articleNode = n
			}
			if mainNode == nil && (tag == "main" || strings.EqualFold(getAttr(n, "role"), "main")) {
				mainNode = n
			}
			if bodyNode == nil && tag == "body" {
				bodyNode = n
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(doc)

	for _, candidate := range []*html.Node{recipeMicrodata, articleNode, mainNode, bodyNode} {
		if candidate != nil {
			return candidate
		}
	}
	return doc
}

func extractReadableTextFromNode(root *html.Node) string {
	var buf bytes.Buffer

	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.CommentNode, html.DoctypeNode:
			return
		case html.TextNode:
			text := collapseInlineWhitespace(n.Data)
			if text != "" {
				if buf.Len() > 0 {
					last := buf.Bytes()[buf.Len()-1]
					if last != '\n' && last != ' ' {
						buf.WriteByte(' ')
					}
				}
				buf.WriteString(text)
			}
			return
		case html.ElementNode:
			tag := strings.ToLower(n.Data)
			if skippedReadableElements[tag] {
				return
			}
			if isHiddenElement(n) {
				return
			}
			if tag == "br" || tag == "hr" {
				buf.WriteByte('\n')
				return
			}
			isBlock := blockReadableElements[tag]
			if isBlock && buf.Len() > 0 {
				buf.WriteByte('\n')
			}
			if tag == "li" {
				buf.WriteString("- ")
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
			if isBlock && buf.Len() > 0 {
				buf.WriteByte('\n')
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)

	return normalizeMultilineText(buf.String())
}

func extractReadableText(doc *html.Node) string {
	root := selectReadableRoot(doc)
	if text := extractReadableTextFromNode(root); text != "" {
		return text
	}
	if root != doc {
		return extractReadableTextFromNode(doc)
	}
	return ""
}

func collapseInlineWhitespace(s string) string {
	var out strings.Builder
	inSpace := false
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' || r == '\u00a0' {
			if !inSpace {
				out.WriteByte(' ')
				inSpace = true
			}
		} else {
			out.WriteRune(r)
			inSpace = false
		}
	}
	return strings.TrimSpace(out.String())
}

func normalizeMultilineText(s string) string {
	lines := strings.Split(s, "\n")
	cleaned := make([]string, 0, len(lines))
	blankCount := 0
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			blankCount++
			if blankCount <= 1 && len(cleaned) > 0 {
				cleaned = append(cleaned, "")
			}
			continue
		}
		blankCount = 0
		cleaned = append(cleaned, trimmed)
	}
	for len(cleaned) > 0 && cleaned[len(cleaned)-1] == "" {
		cleaned = cleaned[:len(cleaned)-1]
	}
	return strings.Join(cleaned, "\n")
}
