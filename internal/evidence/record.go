package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Record is one encoded evidence record, ready for a Sink.
type Record struct {
	// ID names the record: its time, then the hex SHA-256 of Data. IDs sort by
	// time, and the hash shows whether a stored record was altered.
	ID string
	// Key is where the record is stored, a slash-separated path that starts
	// with the host and repository, such as
	// "github.com/org/repo/evaluations/<id>.json".
	Key string
	// Data is the record as indented JSON.
	Data []byte
}

var errNoTime = errors.New("no time given")

// newRecord encodes doc, checks it against schema, and names it. kind is the
// folder for this type of record.
func newRecord(schema *jsonschema.Schema, host, repo, kind string, at time.Time, doc any) (Record, error) {
	if at.IsZero() {
		return Record{}, errNoTime
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return Record{}, err
	}
	data = append(data, '\n')
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err == nil {
		err = schema.Validate(inst)
	}
	if err != nil {
		return Record{}, err
	}
	sum := sha256.Sum256(data)
	id := at.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(sum[:])
	return Record{ID: id, Key: path.Join(host, repo, kind, id+".json"), Data: data}, nil
}

// timestamp formats t as every record stores times: UTC, to the second.
func timestamp(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05Z")
}

// compileSchema compiles an embedded JSON Schema. It panics on a broken one,
// which the tests would catch before a release.
func compileSchema(data []byte) *jsonschema.Schema {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	c := jsonschema.NewCompiler()
	const url = "record.json"
	err = errors.Join(err, c.AddResource(url, doc))
	if err != nil {
		panic("evidence schema: " + err.Error())
	}
	return c.MustCompile(url)
}
