package jira

import "testing"

func TestADFToText(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"null", `null`, ""},
		{"empty", ``, ""},
		{"paragraphs", `{"type":"doc","content":[
			{"type":"paragraph","content":[{"type":"text","text":"Hello "},{"type":"text","text":"world","marks":[{"type":"strong"}]}]},
			{"type":"paragraph","content":[{"type":"text","text":"line1"},{"type":"hardBreak"},{"type":"text","text":"line2"}]}]}`,
			"Hello **world**\n\nline1\nline2"},
		{"heading and rule", `{"type":"doc","content":[
			{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Title"}]},
			{"type":"rule"}]}`, "## Title\n\n---"},
		{"bullet nested", `{"type":"doc","content":[{"type":"bulletList","content":[
			{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"a"}]},
				{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"a1"}]}]}]}]},
			{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"b"}]}]}]}]}`,
			"- a\n  - a1\n- b"},
		{"ordered with start", `{"type":"doc","content":[{"type":"orderedList","attrs":{"order":3},"content":[
			{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"x"}]}]},
			{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"y"}]}]}]}]}`,
			"3. x\n4. y"},
		{"code block", `{"type":"doc","content":[{"type":"codeBlock","attrs":{"language":"sql"},"content":[{"type":"text","text":"SELECT 1;"}]}]}`,
			"```sql\nSELECT 1;\n```"},
		{"blockquote", `{"type":"doc","content":[{"type":"blockquote","content":[
			{"type":"paragraph","content":[{"type":"text","text":"q1"}]},
			{"type":"paragraph","content":[{"type":"text","text":"q2"}]}]}]}`,
			"> q1\n>\n> q2"},
		{"inline nodes", `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"mention","attrs":{"id":"1","text":"@An"}},{"type":"text","text":" see "},
			{"type":"inlineCard","attrs":{"url":"https://x.y/z"}},{"type":"text","text":" "},
			{"type":"emoji","attrs":{"shortName":":smile:","text":"😄"}},{"type":"text","text":" "},
			{"type":"mention","attrs":{"id":"2","text":"Binh"}}]}]}`,
			"@An see https://x.y/z 😄 @Binh"},
		{"link and code marks", `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"text","text":"docs","marks":[{"type":"link","attrs":{"href":"https://d.io"}}]},
			{"type":"text","text":" "},{"type":"text","text":"x","marks":[{"type":"code"}]}]}]}`,
			"[docs](https://d.io) `x`"},
		{"unknown nodes keep text", `{"type":"doc","content":[
			{"type":"panel","attrs":{"panelType":"info"},"content":[{"type":"paragraph","content":[{"type":"text","text":"note"}]}]},
			{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"cell"}]}]}]}]}]}`,
			"note\n\ncell"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ADFToText([]byte(tc.in)); got != tc.want {
				t.Fatalf("got\n%q\nwant\n%q", got, tc.want)
			}
		})
	}
}
