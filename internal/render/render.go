// Package render turns a markdown note into the HTML of its page.
//
// A note may hold any HTML, so its page is made in steps: goldmark renders the markdown, the result is parsed as a
// browser would (which also closes what a note left open) and its links, images and layout are rewritten, then
// bluemonday's allow-list drops everything else. The code blocks and copy buttons are binnacle's own HTML: they are
// left as marks until the end, so the allow-list never has to let a button through.
package render

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html/template"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark/v2"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	east "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/renderer"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/adegoodyer/binnacle/internal/refs"
)

// Links says where a note's relative links and images go. Each takes a path from the source's folder and returns ""
// when there is nowhere to send it. One left out has nowhere, as for a scratch pad, which has no folder.
type Links struct {
	Note  func(p string) string // another note's page
	Image func(p string) string // an image's address
	Other func(p string) string // any other file, such as a script beside the note
}

// Page is a rendered note.
type Page struct {
	HTML template.HTML
	TOC  []Heading
}

// Heading is an entry in the page's table of contents.
type Heading struct {
	ID, Text string
	Level    int
}

// Note renders a note. Its first heading is left out when it is the page's title, which the page shows itself.
func Note(f *refs.File, links Links) (Page, error) {
	nowhere := func(string) string { return "" }
	for _, to := range []*func(string) string{&links.Note, &links.Image, &links.Other} {
		if *to == nil {
			*to = nowhere
		}
	}
	src := []byte(strings.Join(f.Lines, "\n") + "\n")
	r := &note{file: f, src: src, links: links, ids: map[string]bool{}, single: map[ast.Node]bool{}}
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce) // never fails: crypto/rand stops the program instead
	r.nonce = "bn" + hex.EncodeToString(nonce)
	for i, b := range src {
		if b == '\n' {
			r.ends = append(r.ends, i)
		}
	}
	md := goldmark.New(
		goldmark.WithExtensions(extension.NewTable(extension.WithTableCellAlignMethod(extension.TableCellAlignAttribute)),
			extension.Strikethrough, extension.Linkify, extension.TaskList),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(r, 100))),
	)
	doc := md.Parser().Parse(text.NewReader(src))
	r.prepare(doc)
	var b bytes.Buffer
	if err := md.Renderer().Render(&b, src, doc); err != nil {
		return Page{}, err
	}
	body := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(&b, body)
	if err != nil {
		return Page{}, err
	}
	for _, n := range nodes {
		body.AppendChild(n)
	}
	r.rewrite(body)
	var out bytes.Buffer
	for n := range body.ChildNodes() {
		if err := html.Render(&out, n); err != nil {
			return Page{}, err
		}
	}
	s := policy.Sanitize(out.String())
	// a wide table scrolls on its own, reachable from the keyboard. Text can't hold a literal <table>, so these are
	// the real ones
	s = strings.ReplaceAll(s, "<table>", `<div class="md-table" tabindex="0" role="group" aria-label="Table"><table>`)
	s = strings.ReplaceAll(s, "</table>", "</table></div>")
	return Page{HTML: template.HTML(strings.NewReplacer(r.marks...).Replace(s)), TOC: r.toc}, nil //nolint:gosec // sanitised above; the marks are replaced with HTML made here, with the note's text escaped
}

// policy is what may be in a note's page: what markdown makes, plus the raw HTML in ADR 0012. Classes and ids are only
// the ones made here.
var policy = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "hr", "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "li", "blockquote", "pre", "code",
		"em", "strong", "b", "i", "u", "s", "del", "ins", "sub", "sup", "small", "kbd", "mark", "table", "thead", "tbody", "tr",
		"th", "td", "div", "span", "picture", "details", "summary")
	p.AllowNoAttrs().OnElements("span")
	p.AllowAttrs("id").Matching(regexp.MustCompile(`^(h-[\p{L}\p{N}_-]+|L[0-9]+)$`)).Globally()
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^md-[a-z]+( md-[a-z]+)*$`)).Globally()
	p.AllowAttrs("colspan", "rowspan").Matching(bluemonday.Integer).OnElements("th", "td")
	p.AllowAttrs("start").Matching(bluemonday.Integer).OnElements("ol")
	p.AllowAttrs("open").OnElements("details")
	p.AllowAttrs("type").Matching(regexp.MustCompile(`^checkbox$`)).OnElements("input")
	p.AllowAttrs("checked", "disabled", "aria-label").OnElements("input")
	p.AllowRelativeURLs(true)
	p.RequireParseableURLs(true)
	p.AllowURLSchemes("http", "https", "mailto")
	p.AllowAttrs("href").OnElements("a")
	p.AllowAttrs("src").Matching(regexp.MustCompile(`^/refs/`)).OnElements("img")
	p.AllowAttrs("alt").OnElements("img")
	p.AllowAttrs("loading").Matching(regexp.MustCompile(`^lazy$`)).OnElements("img")
	p.AllowAttrs("width", "height").Matching(bluemonday.NumberOrPercent).OnElements("img")
	return p
}()

// note is one rendering.
type note struct {
	file   *refs.File
	src    []byte
	ends   []int // where each line ends
	links  Links
	nonce  string   // begins each mark; random, so a note can't write one
	marks  []string // mark, HTML, mark, HTML, ...
	ids    map[string]bool
	toc    []Heading
	single map[ast.Node]bool // the code spans that are alone in their paragraph, item or cell
}

// mark stands for HTML made here until the note has been sanitised.
func (r *note) mark(h string) string {
	m := r.nonce + "x" + strconv.Itoa(len(r.marks)/2) + "x"
	r.marks = append(r.marks, m, h)
	return m
}

func (r *note) line(offset int) int { return sort.SearchInts(r.ends, offset) + 1 }

// lineID is the id for a line, "" when something already has it.
func (r *note) lineID(n int) string {
	id := "L" + strconv.Itoa(n)
	if r.ids[id] {
		return ""
	}
	r.ids[id] = true
	return id
}

// firstLine is the line a block starts on, 0 when it has no text.
func (r *note) firstLine(n ast.Node) int {
	if n.Type() == ast.TypeInline {
		return 0
	}
	if l := n.Lines(); l != nil && l.Len() > 0 {
		return r.line(l.At(0).Start)
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if l := r.firstLine(c); l > 0 {
			return l
		}
	}
	return 0
}

// prepare gives each block the id of its line, the headings theirs, and finds the code spans that get a copy button.
func (r *note) prepare(doc ast.Node) {
	if h, ok := doc.FirstChild().(*ast.Heading); ok && h.Level == 1 && r.text(h) == r.file.Title {
		doc.RemoveChild(doc, h)
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Heading:
			t := r.text(n)
			id := r.headingID(t)
			n.SetAttributeString("id", []byte(id))
			if n.Level <= 3 && t != "" {
				r.toc = append(r.toc, Heading{ID: id, Text: t, Level: n.Level})
			}
		case *ast.ListItem, *ast.Paragraph, *east.TableRow, *east.TableHeader:
			if l := r.firstLine(n); l > 0 {
				if id := r.lineID(l); id != "" {
					n.SetAttributeString("id", []byte(id))
				}
			}
		}
		switch n.(type) {
		case *ast.TextBlock, *ast.Paragraph, *east.TableCell:
			var spans []ast.Node
			_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
				if _, ok := c.(*ast.CodeSpan); ok && entering {
					spans = append(spans, c)
				}
				return ast.WalkContinue, nil
			})
			if len(spans) == 1 {
				r.single[spans[0]] = true
			}
		}
		return ast.WalkContinue, nil
	})
}

// text is a node's text without its markup.
func (r *note) text(n ast.Node) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch c := c.(type) {
			case *ast.Text:
				b.Write(c.Segment.Value(r.src))
				if c.SoftLineBreak() {
					b.WriteByte(' ')
				}
			case *ast.String:
				b.Write(c.Value)
			case *ast.AutoLink:
				b.Write(c.Label(r.src))
			}
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}

// slug is a heading's anchor by GitHub's rule, so a note's own table of contents works here too.
func slug(s string) string {
	return strings.Map(func(c rune) rune {
		switch {
		case unicode.IsLetter(c) || unicode.IsNumber(c) || c == '-' || c == '_':
			return unicode.ToLower(c)
		case c == ' ':
			return '-'
		}
		return -1
	}, strings.TrimSpace(s))
}

// headingID has a prefix, so that no heading can take the id of something else on the page.
func (r *note) headingID(t string) string {
	base := "h-" + slug(t)
	if base == "h-" {
		base = "h-section"
	}
	id := base
	for i := 1; r.ids[id]; i++ {
		id = base + "-" + strconv.Itoa(i)
	}
	r.ids[id] = true
	return id
}

// RegisterFuncs implements goldmark's renderer.NodeRenderer.
func (r *note) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindHeading, r.heading)
	reg.Register(ast.KindCodeBlock, r.codeBlock)
	reg.Register(ast.KindFencedCodeBlock, r.codeBlock)
	reg.Register(ast.KindCodeSpan, r.codeSpan)
	reg.Register(ast.KindHTMLBlock, r.htmlBlock)
	reg.Register(ast.KindRawHTML, r.rawHTML)
}

func (r *note) heading(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	h := n.(*ast.Heading)
	if !entering {
		_, _ = fmt.Fprintf(w, "</h%d>\n", h.Level)
		return ast.WalkContinue, nil
	}
	id, _ := h.AttributeString("id")
	_, _ = fmt.Fprintf(w, `<h%d id="%s">`, h.Level, id)
	if l := r.firstLine(h); l > 0 {
		if id := r.lineID(l); id != "" {
			_, _ = fmt.Fprintf(w, `<span id="%s"></span>`, id)
		}
	}
	return ast.WalkContinue, nil
}

func (r *note) codeBlock(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering || n.Lines().Len() == 0 {
		return ast.WalkSkipChildren, nil
	}
	lang := ""
	if f, ok := n.(*ast.FencedCodeBlock); ok {
		lang = strings.ToLower(string(f.Language(src)))
	}
	var lines []string
	for i := range n.Lines().Len() {
		seg := n.Lines().At(i)
		lines = append(lines, strings.TrimRight(string(seg.Value(src)), "\r\n"))
	}
	_, _ = w.WriteString("<div>" + r.mark(r.code(lines, r.line(n.Lines().At(0).Start), lang)) + "</div>\n")
	return ast.WalkSkipChildren, nil
}

func (r *note) codeSpan(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if t, ok := c.(*ast.Text); ok {
			b.Write(t.Segment.Value(src))
		}
	}
	s := strings.ReplaceAll(b.String(), "\n", " ")
	_, _ = w.WriteString("<code>" + html.EscapeString(s) + "</code>")
	if r.single[n] {
		_, _ = w.WriteString(r.mark(copyButton(s, "cp-in")))
	}
	return ast.WalkSkipChildren, nil
}

var (
	comment = regexp.MustCompile(`(?s)<!--.*?(-->|$)`)
	tag     = regexp.MustCompile(`^</?([a-zA-Z][a-zA-Z0-9]*)(\s[^<>]*)?/?>`)
)

// rawTags are the tags a note may write itself.
var rawTags = strings.Fields("a b blockquote br center code del details div em h1 h2 h3 h4 h5 h6 hr i img ins kbd li mark ol p picture pre s small span strong sub summary sup table tbody td th thead tr u ul")

// raw keeps the tags a note may use and shows any other as text: "<name>" in a note is a gap to fill in far more often
// than it is HTML, and dropping it would lose part of the sentence. It also keeps an unclosed <title> or <textarea>
// from swallowing the rest of the page.
func raw(s string) string {
	s = comment.ReplaceAllString(s, "")
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '<' {
			b.WriteByte(s[i])
			continue
		}
		m := tag.FindStringSubmatch(s[i:])
		if m == nil || !slices.Contains(rawTags, strings.ToLower(m[1])) {
			b.WriteString("&lt;")
			continue
		}
		b.WriteString(m[0])
		i += len(m[0]) - 1
	}
	return b.String()
}

func (r *note) htmlBlock(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	h := n.(*ast.HTMLBlock)
	var b strings.Builder
	for i := range h.Lines().Len() {
		seg := h.Lines().At(i)
		b.Write(seg.Value(src))
	}
	if h.HasClosure() {
		b.Write(h.ClosureLine.Value(src))
	}
	_, _ = w.WriteString(raw(b.String()))
	return ast.WalkContinue, nil
}

func (r *note) rawHTML(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	h := n.(*ast.RawHTML)
	var b strings.Builder
	for i := range h.Segments.Len() {
		seg := h.Segments.At(i)
		b.Write(seg.Value(src))
	}
	_, _ = w.WriteString(raw(b.String()))
	return ast.WalkSkipChildren, nil
}

// rewrite points links and images at binnacle and turns the layout a note asks for into classes, since the page's
// policy allows no styles of its own. Whatever isn't kept here is gone before the allow-list sees it.
func (r *note) rewrite(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode {
			r.element(c)
		}
		r.rewrite(c)
		c = next
	}
}

func (r *note) element(n *html.Node) {
	was := map[string]string{}
	for _, a := range n.Attr {
		if !strings.Contains(a.Val, r.nonce) { // a mark belongs in the text only
			was[a.Key] = a.Val
		}
	}
	n.Attr = nil
	set := func(k, v string) { n.Attr = append(n.Attr, html.Attribute{Key: k, Val: v}) }
	keep := func(keys ...string) {
		for _, k := range keys {
			if v, ok := was[k]; ok {
				set(k, v)
			}
		}
	}
	keep("id", "colspan", "rowspan", "start", "open")
	if c := layout(n.Data, was["align"], was["style"]); c != "" {
		set("class", c)
	}
	switch n.Data {
	case "center":
		n.Data, n.DataAtom = "div", atom.Div
		set("class", "md-center")
	case "input": // a task list's, as a raw one is shown as text
		keep("type", "checked", "disabled")
		set("aria-label", "Task")
	case "a":
		if h := r.href(was["href"]); h != "" {
			set("href", h)
		}
	case "img":
		r.image(n, was, set, keep)
	}
}

func (r *note) image(n *html.Node, was map[string]string, set func(k, v string), keep func(...string)) {
	src := strings.TrimSpace(was["src"])
	if p, _, ok := r.local(src); ok {
		if u := r.links.Image(p); u != "" {
			set("src", u)
			set("loading", "lazy")
			set("alt", was["alt"])
			keep("width", "height")
			return
		}
	}
	// a picture on another site: the page loads nothing from elsewhere, so it is a link to it
	label := was["alt"]
	n.Data, n.DataAtom, n.Attr = "span", atom.Span, []html.Attribute{{Key: "class", Val: "md-missing"}}
	if u, err := url.Parse(src); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		if label == "" {
			label = u.Host
		}
		label = "Picture: " + label
		linked := false
		for p := n.Parent; p != nil; p = p.Parent {
			linked = linked || p.Data == "a"
		}
		if !linked { // a link can't hold another
			n.Data, n.DataAtom = "a", atom.A
			set("href", u.String())
		}
	} else {
		label = strings.TrimSpace("Picture not found: " + label)
	}
	n.AppendChild(&html.Node{Type: html.TextNode, Data: label})
}

var (
	centred = regexp.MustCompile(`(?i)(text-align|justify-content)\s*:\s*center`)
	flex    = regexp.MustCompile(`(?i)display\s*:\s*flex`)
)

// layout is the classes for a block's align or style.
func layout(tag, align, style string) string {
	var c []string
	if flex.MatchString(style) {
		c = append(c, "md-flex")
	}
	switch {
	case strings.EqualFold(align, "center") || centred.MatchString(style):
		c = append(c, "md-center")
	case strings.EqualFold(align, "right"):
		c = append(c, "md-right")
	}
	if tag == "img" || tag == "center" {
		return ""
	}
	return strings.Join(c, " ")
}

// local is a relative address as a path from the source's folder, and its #part.
func (r *note) local(ref string) (string, string, bool) {
	u, err := url.Parse(ref)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Path == "" {
		return "", "", false
	}
	p := u.Path
	if strings.HasPrefix(p, "/") {
		p = strings.TrimPrefix(path.Clean(p), "/")
	} else {
		p = path.Join(path.Dir(r.file.Path), p)
	}
	if p == ".." || strings.HasPrefix(p, "../") {
		return "", "", false
	}
	return p, u.Fragment, true
}

// href is where a link goes, "" for nowhere - its text stays.
func (r *note) href(ref string) string {
	ref = strings.TrimSpace(ref)
	if f, ok := strings.CutPrefix(ref, "#"); ok {
		return anchor(f)
	}
	p, frag, ok := r.local(ref)
	if !ok {
		if u, err := url.Parse(ref); err == nil && slices.Contains([]string{"http", "https", "mailto"}, u.Scheme) {
			return ref
		}
		return ""
	}
	if u := r.links.Note(p); u != "" {
		return u + anchor(frag)
	}
	if u := r.links.Image(p); u != "" {
		return u
	}
	return r.links.Other(p)
}

func anchor(f string) string {
	if f == "" {
		return ""
	}
	if u, err := url.PathUnescape(f); err == nil {
		f = u
	}
	return "#" + url.PathEscape("h-"+slug(f))
}
