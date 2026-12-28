package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// named returns data as a record with the name its content gives it.
func named(data string) Record {
	sum := sha256.Sum256([]byte(data))
	id := "20261224T010203Z-" + hex.EncodeToString(sum[:])
	return Record{ID: id, Key: "github.com/acme/app/evaluations/" + id + ".json", Data: []byte(data)}
}

func TestAdmissible(t *testing.T) {
	merge, err := NewMerge(fullMerge())
	if err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]Record{"evaluation": mustEvaluation(t, fullEvaluation()), "merge": merge} {
		if err := r.Admissible(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAdmissibleRefuses(t *testing.T) {
	platform := func(r Run) Record {
		e := fullEvaluation()
		e.Run = r
		return mustEvaluation(t, e)
	}
	altered := mustEvaluation(t, fullEvaluation())
	altered.Data = append(altered.Data, ' ')
	otherKey := mustEvaluation(t, fullEvaluation())
	otherKey.Key = "github.com/acme/app/evaluations/other.json"

	for name, tt := range map[string]struct {
		r    Record
		want string
	}{
		"local":          {platform(Run{Platform: "local"}), `platform "local"`},
		"unknown":        {platform(Run{Platform: "unknown"}), `platform "unknown"`},
		"no run":         {platform(Run{}), `platform ""`},
		"other schema":   {named(`{"schema":"x/v1","run":{"platform":"github-actions"}}`), `schema "x/v1"`},
		"not JSON":       {named("record"), "read the record"},
		"altered":        {altered, "does not match its content"},
		"other key":      {otherKey, "does not match its content"},
		"nothing at all": {Record{}, "does not match its content"},
	} {
		if err := tt.r.Admissible(); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: Admissible = %v, want an error with %q", name, err, tt.want)
		}
	}
}
