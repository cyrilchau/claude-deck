package keychain

import "testing"

func TestParseAccount(t *testing.T) {
	sample := `keychain: "/Users/me/Library/Keychains/login.keychain-db"
version: 512
class: "genp"
attributes:
    0x00000007 <blob>="claude-deck-jira"
    0x00000008 <blob>=<NULL>
    "acct"<blob>="me@example.com"
    "cdat"<timedate>=0x32303236313133303033303030305A00  "20261130030000Z\000"
    "svce"<blob>="claude-deck-jira"
`
	tests := []struct {
		name, in, want string
		wantErr        bool
	}{
		{"normal", sample, "me@example.com", false},
		{"null acct", `    "acct"<blob>=<NULL>`, "", true},
		{"missing", `    "svce"<blob>="claude-deck-jira"`, "", true},
		{"hex form", `    "acct"<blob>=0x6DC3A940782E636F6D  "m\303\251@x.com"`, `m\303\251@x.com`, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseAccount(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
