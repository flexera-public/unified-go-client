// Command client-docs adds OpenAPI documentation to an upstream-generated Go client.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/scanner"
	"go/token"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen"
)

type operation struct {
	id          string
	summary     string
	description string
}

type specDocument struct {
	Paths map[string]map[string]json.RawMessage `json:"paths"`
}

type operationSpec struct {
	ID          string `json:"operationId"`
	Summary     string `json:"summary"`
	Description string `json:"description"`
}

type edit struct {
	offset int
	text   string
}

var bodySuffix = regexp.MustCompile(`^With[A-Za-z0-9]+Body$`)

func main() {
	input := flag.String("input", "", "generated Go client")
	spec := flag.String("spec", "", "OpenAPI JSON document")
	flag.Parse()
	if *input == "" || *spec == "" {
		fmt.Fprintln(os.Stderr, "client-docs: --input and --spec are required")
		os.Exit(1)
	}
	if err := run(*input, *spec); err != nil {
		fmt.Fprintln(os.Stderr, "client-docs:", err)
		os.Exit(1)
	}
}

func run(input, spec string) error {
	specData, err := os.ReadFile(spec)
	if err != nil {
		return err
	}
	ops, err := readOperations(specData)
	if err != nil {
		return err
	}
	source, err := os.ReadFile(input)
	if err != nil {
		return err
	}
	result, err := addDocs(source, ops)
	if err != nil {
		return err
	}
	return os.WriteFile(input, result, 0o644)
}

func readOperations(data []byte) ([]operation, error) {
	var spec specDocument
	if err := json.Unmarshal(data, &spec); err != nil {
		return nil, fmt.Errorf("parse OpenAPI: %w", err)
	}
	methods := map[string]bool{"get": true, "put": true, "post": true, "delete": true, "options": true, "head": true, "patch": true, "trace": true}
	byID := map[string]operation{}
	for path, item := range spec.Paths {
		if _, ok := item["$ref"]; ok {
			return nil, fmt.Errorf("path %s uses a $ref; operation mapping requires review", path)
		}
		for method, raw := range item {
			if !methods[method] {
				continue
			}
			var source operationSpec
			if err := json.Unmarshal(raw, &source); err != nil {
				return nil, fmt.Errorf("parse %s %s: %w", method, path, err)
			}
			if source.ID == "" {
				return nil, fmt.Errorf("%s %s has no operationId", method, path)
			}
			id := codegen.ToCamelCase(codegen.ToCamelCase(source.ID))
			if _, exists := byID[id]; exists {
				return nil, fmt.Errorf("operation ID %q is ambiguous after Go normalization", id)
			}
			byID[id] = operation{id: id, summary: strings.TrimSpace(source.Summary), description: strings.TrimSpace(source.Description)}
		}
	}
	if len(byID) == 0 {
		return nil, errors.New("no OpenAPI operations found")
	}
	ops := make([]operation, 0, len(byID))
	for _, op := range byID {
		ops = append(ops, op)
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i].id < ops[j].id })
	return ops, nil
}

func operationFor(name, kind string, ops []operation) (*operation, error) {
	var matched *operation
	for i := range ops {
		op := &ops[i]
		suffix := ""
		switch kind {
		case "method":
			if !strings.HasPrefix(name, op.id) {
				continue
			}
			suffix = strings.TrimPrefix(name, op.id)
			suffix = strings.TrimSuffix(suffix, "WithResponse")
		case "request":
			prefix := "New" + op.id + "Request"
			if !strings.HasPrefix(name, prefix) {
				continue
			}
			suffix = strings.TrimPrefix(name, prefix)
		case "response":
			if name != op.id+"Response" {
				continue
			}
		default:
			return nil, fmt.Errorf("unknown declaration kind %q", kind)
		}
		if suffix != "" && suffix != "WithBody" && !bodySuffix.MatchString(suffix) {
			continue
		}
		if matched != nil {
			return nil, fmt.Errorf("%s %q matches both %s and %s", kind, name, matched.id, op.id)
		}
		matched = op
	}
	return matched, nil
}

func addDocs(source []byte, ops []operation) ([]byte, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "client.go", source, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var edits []edit
	seen := map[string]bool{}
	seenResponses := map[string]bool{}
	add := func(pos token.Pos, doc *ast.CommentGroup, paragraphs ...string) error {
		var additions []string
		existing := ""
		if doc != nil {
			existing = doc.Text()
			for _, c := range doc.List {
				if strings.HasPrefix(c.Text, "//go:") || strings.HasPrefix(c.Text, "//line ") {
					return fmt.Errorf("cannot safely augment compiler directive before %s", fset.Position(pos))
				}
			}
		}
		for _, p := range paragraphs {
			p = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(p, "\r\n", "\n"), "\r", "\n"))
			if p != "" && !strings.Contains(existing, p) {
				additions = append(additions, p)
			}
		}
		if len(additions) == 0 {
			return nil
		}
		offset := fset.Position(pos).Offset
		lineStart := bytes.LastIndexByte(source[:offset], '\n') + 1
		indent := string(source[lineStart:offset])
		if strings.TrimSpace(indent) != "" {
			return fmt.Errorf("declaration is not at start of line: %s", fset.Position(pos))
		}
		var text strings.Builder
		for i, paragraph := range additions {
			if doc != nil || i > 0 {
				fmt.Fprintf(&text, "%s//\n", indent)
			}
			for _, line := range strings.Split(paragraph, "\n") {
				fmt.Fprintf(&text, "%s// %s\n", indent, line)
			}
		}
		edits = append(edits, edit{offset: lineStart, text: text.String()})
		return nil
	}
	addOperation := func(name, kind string, pos token.Pos, doc *ast.CommentGroup, clientMethod bool) error {
		op, err := operationFor(name, kind, ops)
		if err != nil || op == nil {
			return err
		}
		if clientMethod {
			seen[op.id] = true
		}
		first := name + " sends the request."
		if kind == "request" {
			first = name + " constructs the request."
		} else if strings.HasSuffix(name, "WithResponse") {
			first = name + " sends the request and parses the response."
		}
		if op.summary != "" {
			first = name + " " + op.summary
		}
		if op.description != "" {
			if doc != nil && strings.Contains(doc.Text(), "OpenAPI documentation:") {
				return nil
			}
			return add(pos, doc, first, "OpenAPI documentation:", op.description)
		}
		return add(pos, doc, first)
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			kind := "request"
			clientMethod := false
			if d.Recv != nil {
				if len(d.Recv.List) != 1 {
					continue
				}
				receiver := d.Recv.List[0].Type
				if ptr, ok := receiver.(*ast.StarExpr); ok {
					receiver = ptr.X
				}
				id, ok := receiver.(*ast.Ident)
				if !ok || (id.Name != "Client" && id.Name != "ClientWithResponses") {
					continue
				}
				kind = "method"
				clientMethod = id.Name == "Client"
			}
			if err := addOperation(d.Name.Name, kind, d.Pos(), d.Doc, clientMethod); err != nil {
				return nil, err
			}
		case *ast.GenDecl:
			for _, s := range d.Specs {
				t, ok := s.(*ast.TypeSpec)
				if !ok {
					continue
				}
				switch typ := t.Type.(type) {
				case *ast.InterfaceType:
					if t.Name.Name != "ClientInterface" && t.Name.Name != "ClientWithResponsesInterface" {
						continue
					}
					for _, field := range typ.Methods.List {
						if len(field.Names) == 1 {
							if err := addOperation(field.Names[0].Name, "method", field.Pos(), field.Doc, false); err != nil {
								return nil, err
							}
						}
					}
				case *ast.StructType:
					op, err := operationFor(t.Name.Name, "response", ops)
					if err != nil {
						return nil, err
					}
					if op == nil {
						continue
					}
					seenResponses[op.id] = true
					if len(d.Specs) != 1 {
						return nil, fmt.Errorf("response %s is in a grouped type declaration", t.Name.Name)
					}
					if err := add(d.Pos(), d.Doc, t.Name.Name+" contains the HTTP response and any decoded response body for "+op.id+"."); err != nil {
						return nil, err
					}
					for _, field := range typ.Fields.List {
						if len(field.Names) != 1 {
							continue
						}
						name := field.Names[0].Name
						text := name + " contains the decoded response for the matching status and content type."
						switch name {
						case "Body":
							text = "Body contains the raw response body."
						case "HTTPResponse":
							text = "HTTPResponse contains the original HTTP response."
						default:
							if !strings.HasPrefix(name, "JSON") && !strings.HasPrefix(name, "XML") && !strings.HasPrefix(name, "Text") {
								continue
							}
						}
						if err := add(field.Pos(), field.Doc, text); err != nil {
							return nil, err
						}
					}
				}
			}
		}
	}
	for _, op := range ops {
		if !seen[op.id] {
			return nil, fmt.Errorf("no generated client method found for operation %s; generator naming may have changed", op.id)
		}
		if !seenResponses[op.id] {
			return nil, fmt.Errorf("no generated response type found for operation %s; generator naming may have changed", op.id)
		}
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].offset < edits[j].offset })
	var output bytes.Buffer
	last := 0
	for _, e := range edits {
		if e.offset < last {
			return nil, errors.New("overlapping documentation edits")
		}
		output.Write(source[last:e.offset])
		output.WriteString(e.text)
		last = e.offset
	}
	output.Write(source[last:])
	result := output.Bytes()
	stable := false
	for i := 0; i < 5; i++ {
		formatted, err := format.Source(result)
		if err != nil {
			return nil, fmt.Errorf("format documented client: %w", err)
		}
		if bytes.Equal(result, formatted) {
			stable = true
			break
		}
		result = formatted
	}
	if !stable {
		return nil, errors.New("formatting documented client did not stabilize")
	}
	if err := sameCode(source, result); err != nil {
		return nil, err
	}
	return result, nil
}

// sameCode rejects changes to any parsed Go code; comments are added by insertion only.
func sameCode(before, after []byte) error {
	fingerprint := func(src []byte) (string, error) {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "client.go", src, parser.SkipObjectResolution)
		if err != nil {
			return "", err
		}
		var out bytes.Buffer
		err = ast.Fprint(&out, fset, file, func(name string, value reflect.Value) bool {
			return name != "Obj" && name != "Scope" && name != "Unresolved" && value.Type() != reflect.TypeOf(token.Pos(0))
		})
		return out.String(), err
	}
	a, err := fingerprint(before)
	if err != nil {
		return err
	}
	b, err := fingerprint(after)
	if err != nil {
		return err
	}
	if a != b {
		return errors.New("adding documentation changed the generated Go AST")
	}
	if !reflect.DeepEqual(directives(before), directives(after)) {
		return errors.New("adding documentation changed or moved a compiler directive")
	}
	return nil
}

func directives(source []byte) []string {
	fset := token.NewFileSet()
	var s scanner.Scanner
	s.Init(fset.AddFile("client.go", -1, len(source)), source, nil, scanner.ScanComments)
	var pending, result []string
	tokenIndex := 0
	for {
		_, tok, lit := s.Scan()
		if tok == token.COMMENT {
			if strings.HasPrefix(lit, "//go:") || strings.HasPrefix(lit, "// +build") || strings.HasPrefix(lit, "//line ") || strings.HasPrefix(lit, "/*line ") {
				pending = append(pending, lit)
			}
			continue
		}
		for _, directive := range pending {
			result = append(result, fmt.Sprintf("%d\x00%s", tokenIndex, directive))
		}
		pending = nil
		if tok == token.EOF {
			break
		}
		tokenIndex++
	}
	return result
}
