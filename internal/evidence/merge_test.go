package evidence

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func fullMerge() Merge {
	head := strings.Repeat("b", 40)
	at := time.Date(2026, 12, 24, 23, 30, 5, 999, time.FixedZone("", -2*60*60))
	return Merge{
		Host:          "github.com",
		Repo:          "acme/app",
		ChangeID:      "7",
		At:            at,
		MergedSHA:     strings.Repeat("a", 40),
		HeadSHA:       head,
		Method:        "squash",
		EvaluationID:  "20261224T010203Z-" + strings.Repeat("c", 64),
		Author:        Account{ID: "101", Name: "ana", Type: AccountUser},
		CommitAuthors: []Account{{ID: "101", Name: "ana", Type: AccountUser}, {ID: "102", Name: "helper[bot]", Type: AccountBot}, {Type: AccountUnknown}},
		Approvals: []Approval{
			{Approver: Account{ID: "103", Name: "bo", Type: AccountUser}, At: at.Add(-time.Hour), HeadSHA: head, Teams: []string{"security"}},
			{Approver: Account{ID: "104", Type: AccountUser}, At: at.Add(-time.Minute), HeadSHA: head},
		},
	}
}

func TestNewMerge(t *testing.T) {
	bot := fullMerge()
	bot.Author = Account{ID: "105", Name: "renovate[bot]", Type: AccountBot}
	bot.EvaluationID, bot.CommitAuthors, bot.Approvals = "", nil, nil

	// A host that says neither how a change was merged nor which accounts are
	// bots.
	quiet := fullMerge()
	quiet.Host, quiet.Repo, quiet.ChangeID = "git.example.com", "group/subgroup/app", "I8473b95934b5"
	quiet.Method, quiet.Author.Type = "", AccountUnknown

	for name, m := range map[string]Merge{"merge.json": fullMerge(), "merge-bot-bypass.json": bot, "merge-quiet-host.json": quiet} {
		t.Run(name, func(t *testing.T) {
			r, err := NewMerge(m)
			if err != nil {
				t.Fatal(err)
			}
			golden(t, name, r.Data)
			validate(t, MergeSchemaJSON(), r.Data)
			if !strings.HasPrefix(r.Key, m.Host+"/"+m.Repo+"/merges/20261225T013005Z-") {
				t.Errorf("Key = %s", r.Key)
			}
			again, err := NewMerge(m)
			if err != nil || again.ID != r.ID || !bytes.Equal(again.Data, r.Data) {
				t.Errorf("same input gave %s and %s, %v", r.ID, again.ID, err)
			}
			want := `"responsible_user": "author"`
			if m.Author.Type != AccountUser {
				want = `"responsible_user": "unverified"`
			}
			if !bytes.Contains(r.Data, []byte(want)) {
				t.Errorf("record = %s\nwant %s", r.Data, want)
			}
		})
	}
}

func TestNewMergeRejects(t *testing.T) {
	tests := map[string]func(*Merge){
		"no time":               func(m *Merge) { m.At = time.Time{} },
		"repo leaves store":     func(m *Merge) { m.Repo = "acme/.." },
		"no host":               func(m *Merge) { m.Host = "" },
		"no change id":          func(m *Merge) { m.ChangeID = "" },
		"short merged sha":      func(m *Merge) { m.MergedSHA = "abc" },
		"no head":               func(m *Merge) { m.HeadSHA = "" },
		"method is a sentence":  func(m *Merge) { m.Method = "by hand" },
		"bad evaluation id":     func(m *Merge) { m.EvaluationID = "latest" },
		"author without type":   func(m *Merge) { m.Author.Type = "" },
		"author without id":     func(m *Merge) { m.Author.ID = "" },
		"user without id":       func(m *Merge) { m.CommitAuthors[0].ID = "" },
		"approval without time": func(m *Merge) { m.Approvals[0].At = time.Time{} },
		"approval without head": func(m *Merge) { m.Approvals[0].HeadSHA = "" },
		"unknown approver":      func(m *Merge) { m.Approvals[0].Approver.Type = AccountUnknown },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			m := fullMerge()
			change(&m)
			r, err := NewMerge(m)
			if err == nil || !strings.HasPrefix(err.Error(), "merge record: ") || r.Key != "" {
				t.Errorf("NewMerge = %+v, %v; want an error and no record", r, err)
			}
		})
	}
}

func TestMergeSchemaJSONIsACopy(t *testing.T) {
	MergeSchemaJSON()[0] = 'x'
	if MergeSchemaJSON()[0] != '{' {
		t.Error("a caller can change the embedded schema")
	}
}
