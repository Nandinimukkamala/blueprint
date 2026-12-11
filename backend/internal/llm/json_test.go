package llm

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const personSchema = `{"type":"object","required":["name","age"],"additionalProperties":false,
 "properties":{"name":{"type":"string"},"age":{"type":"integer","minimum":0}}}`

type person struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

func jsonSvc(f *Fake) *Service {
	return NewService(Options{Provider: f, Log: quiet(), Sleep: (&sleeps{}).fn, RPM: 6000})
}

func TestGenerateJSONRetriesAfterInvalidOutput(t *testing.T) {
	f := (&Fake{}).Script(
		ok("sure! here you go"),                           // not JSON
		ok(`{"name":"Ada","age":"thirty"}`),               // wrong type
		ok("```json\n{\"name\":\"Ada\",\"age\":36}\n```")) // fenced and valid
	got, err := GenerateJSON[person](context.Background(), jsonSvc(f), user("who?"), []byte(personSchema))
	if err != nil || got != (person{"Ada", 36}) {
		t.Fatalf("got %+v err=%v", got, err)
	}
	reqs := f.Requests()
	if len(reqs) != 3 {
		t.Fatalf("calls=%d", len(reqs))
	}
	last := reqs[2].Messages
	if n := len(last); n != 5 || last[1].Role != RoleAssistant || last[1].Content != "sure! here you go" ||
		!strings.Contains(last[2].Content, "rejected") || !strings.Contains(last[4].Content, "age") {
		t.Fatalf("retry conversation should append the bad reply and the validation error: %+v", last)
	}
	if string(reqs[0].JSONSchema) != personSchema {
		t.Fatal("schema must be passed to the provider")
	}
}

func TestGenerateJSONExhaustion(t *testing.T) {
	f := (&Fake{}).Script(ok(`{}`), ok(`{"name":"x"}`), ok(`[]`), ok(`{"name":"x","age":1}`))
	_, err := GenerateJSON[person](context.Background(), jsonSvc(f), user("who?"), []byte(personSchema))
	var ve *ValidationError
	if !errors.Is(err, ErrValidation) || !errors.As(err, &ve) || ve.Attempts != 3 || f.Calls() != 3 {
		t.Fatalf("err=%v calls=%d", err, f.Calls())
	}
}

func TestGenerateJSONRejectsExtraFieldsAndBadSchema(t *testing.T) {
	f := (&Fake{}).Script(ok(`{"name":"x","age":1,"extra":true}`), ok(`{"name":"x","age":-1}`), ok(`{"name":"x","age":1}`))
	got, err := GenerateJSON[person](context.Background(), jsonSvc(f), user("q"), []byte(personSchema))
	if err != nil || got.Age != 1 || f.Calls() != 3 {
		t.Fatalf("got %+v err=%v calls=%d", got, err, f.Calls())
	}
	if _, err := GenerateJSON[person](context.Background(), jsonSvc(&Fake{}), user("q"), []byte(`{"type":`)); err == nil {
		t.Fatal("broken schema accepted")
	}
}

func TestGenerateJSONProviderErrorIsNotRetriedAsValidation(t *testing.T) {
	f := (&Fake{}).Script(Step{Err: &APIError{Status: 400, Msg: "bad request"}})
	_, err := GenerateJSON[person](context.Background(), jsonSvc(f), user("q"), []byte(personSchema))
	var ae *APIError
	if !errors.As(err, &ae) || errors.Is(err, ErrValidation) || f.Calls() != 1 {
		t.Fatalf("err=%v calls=%d", err, f.Calls())
	}
}

func TestGenerateJSONDoesNotCacheInvalidOutput(t *testing.T) {
	ms := NewMemStore()
	f := (&Fake{}).Script(ok(`nope`), ok(`{"name":"Ada","age":1}`))
	s := NewService(Options{Provider: f, Store: ms, Log: quiet(), RPM: 6000})
	req := user("who?")
	req.CacheKey = "person.v1"
	if _, err := GenerateJSON[person](context.Background(), s, req, []byte(personSchema)); err != nil {
		t.Fatal(err)
	}
	if ms.Puts != 1 {
		t.Fatalf("only the valid reply may be cached, puts=%d", ms.Puts)
	}
}

func TestGenerateJSONDoesNotMutateCallerMessages(t *testing.T) {
	f := (&Fake{}).Script(ok(`x`), ok(`{"name":"a","age":1}`))
	req := Request{Messages: make([]Message, 1, 8)}
	req.Messages[0] = Message{Role: RoleUser, Content: "q"}
	if _, err := GenerateJSON[person](context.Background(), jsonSvc(f), req, []byte(personSchema)); err != nil {
		t.Fatal(err)
	}
	if len(req.Messages) != 1 || req.Messages[0].Content != "q" || req.Messages[:2][1].Content != "" {
		t.Fatalf("caller's request was modified: %+v", req.Messages[:2])
	}
}

func TestGenerateJSONHonorsCancellation(t *testing.T) {
	f := &Fake{Delay: 5 * time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := GenerateJSON[person](ctx, jsonSvc(f), user("q"), []byte(personSchema)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v", err)
	}
}
