package main

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// One caller's bad request must not take the model away from the others.

const withTools = `{"model":"auto","messages":[{"role":"user","content":"x"}],"tools":[{"type":"function","function":{"name":"f"}}]}`

// badOnce answers every request except those that say "bad", which get the refusal.
func badOnce(code int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if b, _ := io.ReadAll(r.Body); strings.Contains(string(b), "bad") {
			status(code, body)(w, r)
			return
		}
		okJSON("fine")(w, r)
	}
}

func TestMalformedToolCallIsTheCallersErrorOnly(t *testing.T) {
	refusal := `{"error":{"message":"Error in applying chat template: tool call arguments must be valid JSON"}}`
	r, srv := newTestRouter(t, newFake(t, badOnce(400, refusal))) // never answered before: only the text can tell

	resp, body := post(t, srv, strings.Replace(withTools, `"x"`, `"bad"`, 1))
	if resp.StatusCode != 400 || !strings.Contains(body, "must be valid JSON") {
		t.Fatalf("the caller got %d %s, want its own 400", resp.StatusCode, body)
	}
	if s := statusOf(r, "p1/m"); s.Tools == "no" || s.State != "ok" {
		t.Fatalf("one bad request left tools=%s state=%s", s.Tools, s.State)
	}
	if resp, body := post(t, srv, withTools); resp.StatusCode != 200 {
		t.Fatalf("the next caller with tools got %d %s", resp.StatusCode, body)
	}
}

func TestRefusedParameterDoesNotBenchTheModel(t *testing.T) {
	refusal := `[{"error":{"code":400,"message":"Thinking level MINIMAL is not supported for this model. Please retry with other thinking level.","status":"INVALID_ARGUMENT"}}]`
	r, srv := newTestRouter(t, newFake(t, badOnce(400, refusal)))

	if resp, _ := post(t, srv, strings.Replace(plain, "hi", "bad", 1)); resp.StatusCode != 400 {
		t.Fatalf("the caller got %d, want its own 400", resp.StatusCode)
	}
	if s := statusOf(r, "p1/m"); s.State != "ok" {
		t.Fatalf("state %s after one refused parameter", s.State)
	}
	if resp, _ := post(t, srv, plain); resp.StatusCode != 200 {
		t.Fatalf("the next caller got %d", resp.StatusCode)
	}
}

func TestOneNotFoundFromAWorkingModelIsNotBelieved(t *testing.T) {
	r, srv := newTestRouter(t, newFake(t, badOnce(404, "{\"error\":{\"message\":\"The model `x` does not exist.\"}}")))
	post(t, srv, plain)
	post(t, srv, strings.Replace(plain, "hi", "bad", 1))
	if s := statusOf(r, "p1/m"); s.State != "ok" {
		t.Fatalf("state %s after one 404 from a model that just answered", s.State)
	}
	if resp, _ := post(t, srv, plain); resp.StatusCode != 200 {
		t.Fatalf("the next caller got %d", resp.StatusCode)
	}
}

func TestWorkingModelThatIsReallyGoneIsLeftAlone(t *testing.T) {
	var gone atomic.Bool
	a := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		if gone.Load() {
			status(404, `{"error":{"message":"model m is no longer available"}}`)(w, r)
			return
		}
		okJSON("fine")(w, r)
	})
	r, srv := newTestRouter(t, a)
	post(t, srv, plain)
	gone.Store(true)
	for range breakerThreshold + 2 {
		post(t, srv, plain)
	}
	if n := a.calls.Load(); n != 1+breakerThreshold {
		t.Fatalf("%d calls, want the breaker to stop them after %d refusals", n, breakerThreshold)
	}
	// Once the last answer is old, a single refusal is enough.
	m := r.models[0]
	m.mu.Lock()
	m.lastOK, m.openUntil = time.Now().Add(-provenFor-time.Minute), time.Time{}
	m.mu.Unlock()
	post(t, srv, plain)
	if s := statusOf(r, "p1/m"); s.State != "gone" {
		t.Fatalf("state %s, want gone", s.State)
	}
}

func TestToolsAnsweredBeforeOutweighOneRefusal(t *testing.T) {
	t.Setenv("ROUTER_STATE", filepath.Join(t.TempDir(), "state.json"))
	refusal := `{"error":{"message":"this model does not support tools"}}`
	r, srv := newTestRouter(t, newFake(t, badOnce(400, refusal)))
	post(t, srv, withTools)
	bad := strings.Replace(withTools, `"x"`, `"bad"`, 1)
	post(t, srv, bad)
	if s := statusOf(r, "p1/m"); s.Tools == "no" {
		t.Fatal("a model that just answered with tools was marked as having none")
	}
	// The proof outlives a restart.
	if err := r.SaveState(); err != nil {
		t.Fatal(err)
	}
	r2 := NewRouter(r.seed, r.cfg, func(string) string { return "key" })
	if err := r2.LoadState(); err != nil {
		t.Fatal(err)
	}
	r2.Discover(t.Context())
	m := r2.models[0]
	ri := &reqInfo{hasTools: true}
	m.recordFailure(failUnsupported, 0, refusal, ri)
	if m.tools == capNo {
		t.Fatal("the proof was lost in a restart")
	}
	m.toolsOK = time.Now().Add(-provenFor - time.Minute)
	m.recordFailure(failUnsupported, 0, refusal, ri)
	if m.tools != capNo {
		t.Fatal("old proof still outweighs the refusal")
	}
}

func TestImageRefusalDoesNotTakeToolsAway(t *testing.T) {
	msg := `[{"error":{"code":400,"message":"Image input modality is not enabled for this model","status":"INVALID_ARGUMENT"}}]`
	ri := &reqInfo{hasTools: true, hasImage: true}
	k, _ := classify(400, http.Header{}, []byte(msg), ri)
	if k != failUnsupported {
		t.Fatalf("classified %s", k)
	}
	m := &Model{Provider: &Provider{}}
	m.recordFailure(k, 0, msg, ri)
	if m.vision != capNo || m.tools == capNo {
		t.Fatalf("vision=%s tools=%s, want only vision off", m.vision, m.tools)
	}
}

func TestContextLimitIsReadFromTheRefusal(t *testing.T) {
	msg := "This model's maximum context length is 131072 tokens. However, you requested 140000 tokens. Please reduce the length of the messages."
	m := &Model{Provider: &Provider{}}
	m.recordFailure(failTooLarge, 0, msg, &reqInfo{estTokens: 60}) // the estimate was far too low
	if m.context != 131072 {
		t.Fatalf("context %d, want 131072", m.context)
	}
}

// Texts marked "seen" are refusals the router has met in use.
func TestRefusalIsAboutTheModelOrTheRequest(t *testing.T) {
	tools, image, both := &reqInfo{hasTools: true}, &reqInfo{hasImage: true}, &reqInfo{hasTools: true, hasImage: true}
	for i, c := range []struct {
		status int
		ri     *reqInfo
		msg    string
		want   failKind
	}{
		// The model has no tools or no vision.
		{400, tools, `Function calling is not enabled for this model`, failUnsupported}, // seen
		{400, tools, `registry.ollama.ai/library/gemma:2b does not support tools`, failUnsupported},
		{400, tools, "`tool calling` is not supported with this model", failUnsupported},
		{400, tools, `Tool use is not supported for example/model-8b`, failUnsupported},
		{400, tools, `\"auto\" tool choice requires --enable-auto-tool-choice and --tool-call-parser to be set`, failUnsupported},
		{404, tools, `No endpoints found that support tool use. Try disabling \"f\".`, failUnsupported},
		{422, tools, `This model doesn't support function calling.`, failUnsupported},
		{404, image, `No endpoints found that support image input`, failUnsupported},
		{400, image, `example/model is not a multimodal model`, failUnsupported},
		{400, both, `This model does not support image input`, failUnsupported},
		// The request is at fault.
		{400, tools, `Error in applying chat template: tool call arguments must be valid JSON`, failClient}, // seen
		{400, tools, `An assistant message with 'tool_calls' must be followed by tool messages responding to each 'tool_call_id'`, failClient},
		{400, tools, `Invalid schema for function 'f': 'strin' is not valid under any of the given schemas`, failClient},
		{400, tools, `parallel tool calls are not supported for this model`, failClient},
		{400, tools, `This model does not support tool choice 'required'`, failClient},
		{400, tools, `tools are not supported when response_format is set`, failClient},
		{400, image, `Unable to process input image`, failClient},
		{400, image, `image format is not supported`, failClient},
		{400, tools, `Thinking level MINIMAL is not supported for this model. Please retry with other thinking level.`, failClient}, // seen
		{400, tools, `max_output_tokens is not supported for this model.`, failClient},                                              // seen
		{403, tools, `Your input was flagged by moderation`, failPolicy},
		// The model is not served.
		{400, tools, `The requested model 'x/y:free' does not exist. Please use an exact model id`, failNotFound}, // seen
		{400, tools, `The requested model \"x/y\" is no longer available. Pick another model`, failNotFound},      // seen
		{400, tools, `The requested model 'x/y' is not supported by any provider you have enabled`, failNotFound},
		{400, tools, `The requested combination of response modalities (TEXT) is not supported by the model.`, failNotFound}, // seen
		{404, tools, `Function '8c55': Not found for account 'a'`, failNotFound},                                             // seen
		{404, tools, `models/m is not found for API version v1main, or is not supported for generateContent.`, failNotFound}, // seen
	} {
		body := fmt.Sprintf(`{"error":{"message":"%s","code":%d}}`, c.msg, c.status)
		if got, _ := classify(c.status, http.Header{}, []byte(body), c.ri); got != c.want {
			t.Errorf("%d: %d %s: got %s, want %s", i, c.status, c.msg, got, c.want)
		}
	}
}
