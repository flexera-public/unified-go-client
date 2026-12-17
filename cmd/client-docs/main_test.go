package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestAddDocsPreservesCodeAndExistingComments(t *testing.T) {
	source := []byte(`package example

//go:generate echo original

type Client struct{}
type ClientInterface interface {
	// ListWidgets request
	ListWidgets()
}

// ListWidgets has upstream documentation.
func (c *Client) ListWidgets() {
	// An implementation comment.
}

// NewListWidgetsRequest retains this upstream comment.
func NewListWidgetsRequest() {}

type ListWidgetsResponse struct {
	Body []byte
	HTTPResponse *struct{}
	JSON200 *struct{}
}
`)
	ops := []operation{{id: "ListWidgets", summary: "List widgets", description: "First line.\nSecond line with // text."}}
	result, err := addDocs(source, ops)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"//go:generate echo original",
		"// ListWidgets has upstream documentation.",
		"// An implementation comment.",
		"// NewListWidgetsRequest retains this upstream comment.",
		"// ListWidgets List widgets",
		"// Second line with // text.",
		"// ListWidgetsResponse contains the HTTP response",
		"// JSON200 contains the decoded response",
	} {
		if !bytes.Contains(result, []byte(want)) {
			t.Errorf("missing %q", want)
		}
	}
	if err := sameCode(source, result); err != nil {
		t.Fatal(err)
	}
	repeated, err := addDocs(result, ops)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(result, repeated) {
		t.Fatal("documentation processing is not idempotent")
	}
}

func TestReadOperationsRejectsAmbiguousNames(t *testing.T) {
	for _, spec := range []string{
		`{"paths":{"/a":{"get":{"responses":{}}}}}`,
		`{"paths":{"/a":{"get":{"operationId":"foo_bar"}},"/b":{"post":{"operationId":"FooBar"}}}}`,
		`{"paths":{"/a":{"$ref":"#/paths/~1b"}}}`,
	} {
		if _, err := readOperations([]byte(spec)); err == nil {
			t.Errorf("expected mapping error for %s", spec)
		}
	}
}

func TestAddDocsRejectsMissingOperation(t *testing.T) {
	_, err := addDocs([]byte("package example\ntype Client struct{}\n"), []operation{{id: "Missing"}})
	if err == nil || !strings.Contains(err.Error(), "no generated client method") {
		t.Fatalf("expected missing operation error, got %v", err)
	}
}

func TestOperationForRejectsAmbiguousSuffix(t *testing.T) {
	_, err := operationFor("ThingWithBody", "method", []operation{{id: "Thing"}, {id: "ThingWithBody"}})
	if err == nil {
		t.Fatal("expected ambiguous operation mapping to fail")
	}
}

func TestSameCodeRejectsFunctionalChanges(t *testing.T) {
	if err := sameCode([]byte("package p\nfunc f() int { return 1 }"), []byte("package p\nfunc f() int { return 2 }")); err == nil {
		t.Fatal("expected functional change to fail")
	}
}

func TestSameCodeRejectsDirectiveChanges(t *testing.T) {
	before := []byte("package p\n//go:noinline\nfunc f() {}\n")
	after := []byte("package p\nfunc f() {}\n")
	if err := sameCode(before, after); err == nil {
		t.Fatal("expected missing compiler directive to fail")
	}
	before = []byte("package p\n//go:noinline\nfunc f() {}\nfunc g() {}\n")
	after = []byte("package p\nfunc f() {}\n//go:noinline\nfunc g() {}\n")
	if err := sameCode(before, after); err == nil {
		t.Fatal("expected moved compiler directive to fail")
	}
}
