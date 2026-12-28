package anthropic

import (
	"net/http"
	"testing"
	"testing/synctest"

	"github.com/zendern/priskinator/internal/ai/provider"
	"github.com/zendern/priskinator/internal/ai/provider/providertest"
)

// responses are in the Messages API's format, which Claude keeps on every
// cloud. Only the error's format differs.
var responses = providertest.Responses{
	Finished: `{"id":"msg_1","model":"claude","content":[{"type":"text","text":"{\"risk\":\"low\"}"}],` +
		`"stop_reason":"end_turn","usage":{"input_tokens":1200,"output_tokens":250}}`,
	CutOff:   `{"id":"msg_1","model":"claude","content":[{"type":"text","text":"{\"risk\":\"low\"}"}],"stop_reason":"max_tokens"}`,
	Declined: `{"id":"msg_1","model":"claude","content":[],"stop_reason":"refusal","stop_details":{"type":"refusal","category":"cyber"}}`,
	Empty:    `{"id":"msg_1","model":"claude","content":[],"stop_reason":"end_turn"}`,
	Invalid:  `{"type":"error","error":{"type":"invalid_request_error","message":"bad\n::error::"}}`,
}

func TestContract(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		if err := providertest.Check(t.Context(), func(rt http.RoundTripper) (provider.Provider, error) {
			return New(Config{Model: "claude", Getenv: getenv, Transport: rt})
		}, responses); err != nil {
			t.Error(err)
		}
	})
}
