package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
)

// Admissible returns an error when r must not go into a store of real
// evidence, which nobody can take it out of again. An evaluation must say that
// it ran on a supported CI platform, so a local or unknown run is refused (ADR
// 0030). A merge record has no run to check. The key must also name the
// record's own hash, because a write-once store tells records apart by it (ADR
// 0043).
func (r Record) Admissible() error {
	sum := sha256.Sum256(r.Data)
	if !strings.HasSuffix(r.ID, "-"+hex.EncodeToString(sum[:])) || path.Base(r.Key) != r.ID+".json" {
		return errors.New("the record's name does not match its content")
	}
	var doc struct {
		Schema string `json:"schema"`
		Run    Run    `json:"run"`
	}
	if err := json.Unmarshal(r.Data, &doc); err != nil {
		return fmt.Errorf("read the record: %w", err)
	}
	if doc.Schema == MergeSchema {
		return nil
	}
	if doc.Schema != EvaluationSchema {
		return fmt.Errorf("unknown record schema %q", doc.Schema)
	}
	if doc.Run.Platform != platformGitHubActions {
		return fmt.Errorf("an evaluation on platform %q is not evidence: want %s", doc.Run.Platform, platformGitHubActions)
	}
	return nil
}
