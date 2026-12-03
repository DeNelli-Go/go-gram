package gogram

import "strings"

// Parse modes for SendMessage, EditMessage and Config.ParseMode.
const (
	ParseNone     = ""
	ParseHTML     = "html"
	ParseMarkdown = "markdown"
)

// utf16Units counts Telegram-style entity offsets: UTF-16 code units.
func utf16Units(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// parseText converts formatted text to plain text plus TL entities.
// mode is ParseHTML or ParseMarkdown; anything else returns the text unchanged.
func parseText(text, mode string) (string, []*Object, error) {
	switch strings.ToLower(mode) {
	case ParseHTML:
		return parseHTML(text)
	case ParseMarkdown:
		return parseMarkdown(text)
	}
	return text, nil, nil
}

// ---- HTML ----

type htmlSpan struct {
	tag, attrs string
	start      int
}

var htmlEscapes = strings.NewReplacer(
	"&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&#x27;", "'", "&amp;", "&",
)

// parseHTML supports <b>/<strong>, <i>/<em>, <u>/<ins>, <s>/<strike>/<del>,
// <code>, <pre> (language via <code class="language-x">), <a href>,
// <spoiler>/<tg-spoiler> and <blockquote>. Unknown tags are kept as literal text.
func parseHTML(s string) (string, []*Object, error) {
	var out strings.Builder
	var stack []htmlSpan
	var ents []*Object
	i := 0
	for i < len(s) {
		if s[i] != '<' {
			j := strings.IndexByte(s[i:], '<')
			if j < 0 {
				j = len(s) - i
			}
			out.WriteString(htmlEscapes.Replace(s[i : i+j]))
			i += j
			continue
		}
		end := strings.IndexByte(s[i:], '>')
		if end < 0 {
			out.WriteString(s[i:])
			break
		}
		tag := s[i+1 : i+end]
		i += end + 1
		closing := strings.HasPrefix(tag, "/")
		tag = strings.TrimPrefix(tag, "/")
		name, attrs, _ := strings.Cut(tag, " ")
		name = strings.ToLower(strings.TrimSpace(name))
		attrs = strings.TrimSpace(attrs)
		canon := map[string]string{
			"b": "b", "strong": "b", "i": "i", "em": "i", "u": "u", "ins": "u",
			"s": "s", "strike": "s", "del": "s", "code": "code", "pre": "pre",
			"a": "a", "spoiler": "spoiler", "tg-spoiler": "spoiler", "blockquote": "blockquote",
		}[name]
		if canon == "" {
			continue // drop unknown tags but keep their text
		}
		if !closing {
			// <pre><code class="language-go"> carries the language
			lang := ""
			if canon == "pre" && strings.HasPrefix(s[i:], "<code") {
				ce := strings.IndexByte(s[i:], '>')
				if ce >= 0 {
					ct := s[i : i+ce+1]
					if m := strings.Index(ct, "language-"); m >= 0 {
						rest := ct[m+len("language-"):]
						if q := strings.IndexAny(rest, `"'>`); q >= 0 {
							lang = rest[:q]
						}
					}
					i += ce + 1
				}
			}
			if canon == "a" {
				attrs = extractHref(attrs)
			}
			if canon == "pre" && lang != "" {
				attrs = lang
			} else if canon == "pre" {
				attrs = ""
			}
			stack = append(stack, htmlSpan{canon, attrs, utf16Units(out.String())})
			continue
		}
		// closing: pop to the matching open tag
		idx := -1
		for k := len(stack) - 1; k >= 0; k-- {
			if stack[k].tag == canon {
				idx = k
				break
			}
		}
		if idx < 0 {
			continue
		}
		sp := stack[idx]
		stack = stack[:idx]
		if e := makeEntity(sp.tag, sp.attrs, int32(sp.start), int32(utf16Units(out.String())-sp.start)); e != nil {
			ents = append(ents, e)
		}
	}
	// unclosed tags apply to the end of the text
	for k := len(stack) - 1; k >= 0; k-- {
		sp := stack[k]
		if e := makeEntity(sp.tag, sp.attrs, int32(sp.start), int32(utf16Units(out.String())-sp.start)); e != nil {
			ents = append(ents, e)
		}
	}
	return out.String(), sortEntities(ents), nil
}

func extractHref(attrs string) string {
	for _, q := range []byte{'"', '\''} {
		if m := strings.Index(attrs, "href="+string(q)); m >= 0 {
			rest := attrs[m+6:]
			if e := strings.IndexByte(rest, q); e >= 0 {
				return rest[:e]
			}
		}
	}
	if m := strings.Index(attrs, "href="); m >= 0 {
		rest := attrs[m+5:]
		if e := strings.IndexAny(rest, " \t"); e >= 0 {
			return rest[:e]
		}
		return rest
	}
	return ""
}

func makeEntity(tag, arg string, off, length int32) *Object {
	if length <= 0 {
		return nil
	}
	switch tag {
	case "b":
		return TL("messageEntityBold", "offset", off, "length", length)
	case "i":
		return TL("messageEntityItalic", "offset", off, "length", length)
	case "u":
		return TL("messageEntityUnderline", "offset", off, "length", length)
	case "s":
		return TL("messageEntityStrike", "offset", off, "length", length)
	case "code":
		return TL("messageEntityCode", "offset", off, "length", length)
	case "pre":
		return TL("messageEntityPre", "offset", off, "length", length, "language", arg)
	case "a":
		if arg == "" {
			return nil
		}
		return TL("messageEntityTextUrl", "offset", off, "length", length, "url", arg)
	case "spoiler":
		return TL("messageEntitySpoiler", "offset", off, "length", length)
	case "blockquote":
		return TL("messageEntityBlockquote", "offset", off, "length", length)
	}
	return nil
}

func sortEntities(ents []*Object) []*Object {
	// stable insertion sort by offset (entity lists are short)
	for i := 1; i < len(ents); i++ {
		for j := i; j > 0 && ents[j-1].Int("offset") > ents[j].Int("offset"); j-- {
			ents[j-1], ents[j] = ents[j], ents[j-1]
		}
	}
	return ents
}

// ---- Markdown ----

// parseMarkdown supports **bold**, __italic__, --underline--, ~~strike~~,
// ||spoiler||, `code`, ```pre (optionally ```lang), and [text](url).
func parseMarkdown(s string) (string, []*Object, error) {
	var ents []*Object
	out, _ := mdInline(s, &ents)
	return out, sortEntities(ents), nil
}

// mdInline parses s and returns plain text, appending entities with offsets
// relative to the start of s's own output (callers shift as needed).
func mdInline(s string, ents *[]*Object) (string, int) {
	var out strings.Builder
	i := 0
	base := 0
	shift := 0
	for i < len(s) {
		var tag, closer string
		switch {
		case strings.HasPrefix(s[i:], "```"):
			tag, closer = "pre3", "```"
		case strings.HasPrefix(s[i:], "**"):
			tag, closer = "b", "**"
		case strings.HasPrefix(s[i:], "__"):
			tag, closer = "i", "__"
		case strings.HasPrefix(s[i:], "--"):
			tag, closer = "u", "--"
		case strings.HasPrefix(s[i:], "~~"):
			tag, closer = "s", "~~"
		case strings.HasPrefix(s[i:], "||"):
			tag, closer = "spoiler", "||"
		case s[i] == '`':
			tag, closer = "code", "`"
		case s[i] == '[':
			if txt, url, n, ok := mdLink(s[i:]); ok {
				inner, _ := mdInline(txt, ents)
				for k := len(*ents) - countFresh(ents, base); k < len(*ents); k++ {
					shiftEntity((*ents)[k], int32(utf16Units(out.String())))
				}
				*ents = append(*ents, TL("messageEntityTextUrl",
					"offset", int32(utf16Units(out.String())), "length", int32(utf16Units(inner)), "url", url))
				out.WriteString(inner)
				i += n
				base = len(*ents)
				continue
			}
			out.WriteByte(s[i])
			i++
			continue
		default:
			out.WriteByte(s[i])
			i++
			continue
		}
		_ = shift
		start := i + len(closer)
		lang := ""
		if tag == "pre3" {
			// optional language right after the opening fence
			if e := strings.IndexAny(s[start:], "`\n"); e > 0 && s[start+e] == '\n' {
				lang = s[start : start+e]
				start += e + 1
			}
		}
		end := strings.Index(s[start:], closer)
		if end < 0 {
			out.WriteString(s[i : i+len(closer)])
			i += len(closer)
			continue
		}
		inner := s[start : start+end]
		i = start + end + len(closer)
		var plain string
		if tag == "code" || tag == "pre3" {
			plain = inner // no formatting inside code
		} else {
			plain, _ = mdInline(inner, ents)
			for k := base; k < len(*ents); k++ {
				shiftEntity((*ents)[k], int32(utf16Units(out.String())))
			}
		}
		mk := tag
		if tag == "pre3" {
			mk = "pre"
		}
		if e := makeEntity(mk, lang, int32(utf16Units(out.String())), int32(utf16Units(plain))); e != nil {
			*ents = append(*ents, e)
		}
		out.WriteString(plain)
		base = len(*ents)
	}
	return out.String(), 0
}

func countFresh(ents *[]*Object, base int) int {
	n := len(*ents) - base
	if n < 0 {
		return 0
	}
	return n
}

func shiftEntity(e *Object, by int32) {
	e.Fields["offset"] = int32(e.Int("offset")) + by
}

// mdLink parses [text](url) at the start of s, returning the text, the URL and
// the total consumed length.
func mdLink(s string) (text, url string, n int, ok bool) {
	if !strings.HasPrefix(s, "[") {
		return "", "", 0, false
	}
	cb := strings.Index(s, "](")
	if cb < 0 {
		return "", "", 0, false
	}
	end := strings.IndexByte(s[cb+2:], ')')
	if end < 0 {
		return "", "", 0, false
	}
	return s[1:cb], s[cb+2 : cb+2+end], cb + 2 + end + 1, true
}
