package gogram

import "testing"

func TestHTMLBasic(t *testing.T) {
	txt, ents, err := parseText(`Hello <b>bold</b> and <i>italic</i>`, "html")
	if err != nil {
		t.Fatal(err)
	}
	if txt != "Hello bold and italic" {
		t.Fatalf("text: %q", txt)
	}
	if len(ents) != 2 || ents[0].Name != "messageEntityBold" || ents[1].Name != "messageEntityItalic" {
		t.Fatalf("ents: %v", ents)
	}
	if ents[0].Int("offset") != 6 || ents[0].Int("length") != 4 {
		t.Fatalf("bold span: %v", ents[0])
	}
	if ents[1].Int("offset") != 15 || ents[1].Int("length") != 6 {
		t.Fatalf("italic span: %v", ents[1])
	}
}

func TestHTMLNestedAndLink(t *testing.T) {
	txt, ents, _ := parseText(`<b>bold <a href="https://x.dev">link</a></b>`, "html")
	if txt != "bold link" {
		t.Fatalf("text: %q", txt)
	}
	if len(ents) != 2 {
		t.Fatalf("ents: %v", ents)
	}
	var link, bold *Object
	for _, e := range ents {
		switch e.Name {
		case "messageEntityTextUrl":
			link = e
		case "messageEntityBold":
			bold = e
		}
	}
	if link == nil || bold == nil {
		t.Fatalf("missing: %v", ents)
	}
	if link.Str("url") != "https://x.dev" || link.Int("offset") != 5 || link.Int("length") != 4 {
		t.Fatalf("link: %v", link)
	}
	if bold.Int("offset") != 0 || bold.Int("length") != 9 {
		t.Fatalf("bold: %v", bold)
	}
}

func TestHTMLEntitiesAndUTF16(t *testing.T) {
	txt, ents, _ := parseText(`a &lt;3 😀 <b>x</b>`, "html")
	if txt != "a <3 😀 x" {
		t.Fatalf("text: %q", txt)
	}
	// "a <3 " is 5 units, the emoji is 2 UTF-16 units, then a space -> bold starts at 8
	if ents[0].Int("offset") != 8 {
		t.Fatalf("offset: %v", ents[0])
	}
}

func TestHTMLPreLanguage(t *testing.T) {
	txt, ents, _ := parseText(`<pre><code class="language-go">fmt.Println()</code></pre>`, "html")
	if txt != "fmt.Println()" {
		t.Fatalf("text: %q", txt)
	}
	if len(ents) != 1 || ents[0].Name != "messageEntityPre" || ents[0].Str("language") != "go" {
		t.Fatalf("ents: %v", ents)
	}
}

func TestMarkdownBasic(t *testing.T) {
	txt, ents, err := parseText("**bold** `code` [x](https://y.dev)", "markdown")
	if err != nil {
		t.Fatal(err)
	}
	if txt != "bold code x" {
		t.Fatalf("text: %q", txt)
	}
	if len(ents) != 3 {
		t.Fatalf("ents: %v", ents)
	}
	names := map[string]bool{}
	for _, e := range ents {
		names[e.Name] = true
	}
	for _, w := range []string{"messageEntityBold", "messageEntityCode", "messageEntityTextUrl"} {
		if !names[w] {
			t.Fatalf("missing %s in %v", w, ents)
		}
	}
}

func TestMarkdownNestedAndLiteral(t *testing.T) {
	txt, ents, _ := parseText("**bold _not italics_ end** and ** unclosed", "markdown")
	if txt != "bold _not italics_ end and ** unclosed" {
		t.Fatalf("text: %q", txt)
	}
	if len(ents) != 1 || ents[0].Int("offset") != 0 || ents[0].Int("length") != 22 {
		t.Fatalf("ents: %v", ents)
	}
}

func TestMarkdownCodeNotParsed(t *testing.T) {
	txt, ents, _ := parseText("`**not bold**`", "markdown")
	if txt != "**not bold**" {
		t.Fatalf("text: %q", txt)
	}
	if len(ents) != 1 || ents[0].Name != "messageEntityCode" {
		t.Fatalf("ents: %v", ents)
	}
}

func TestParseNone(t *testing.T) {
	txt, ents, _ := parseText("<b>x</b>", "")
	if txt != "<b>x</b>" || ents != nil {
		t.Fatalf("%q %v", txt, ents)
	}
}
