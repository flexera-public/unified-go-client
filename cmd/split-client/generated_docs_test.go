package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratedDocumentationSurvivesSplitting(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	spec := filepath.Join(dir, "spec.json")
	input := filepath.Join(dir, "client.go")
	config := filepath.Join(dir, "config.yaml")
	namespaces := filepath.Join(dir, "specs.yaml")
	writeTestFile(t, spec, `{
  "openapi": "3.0.3",
  "info": {"title": "Documentation test", "version": "1"},
  "servers": [{"url": "https://api.example.com"}],
  "paths": {
    "/widgets": {
      "get": {
        "operationId": "Budget_ListWidgets",
        "summary": "List widgets",
        "description": "First line.\nSecond line with // text.",
        "responses": {"200": {"description": "OK", "content": {
          "application/json": {"schema": {"$ref": "#/components/schemas/Budget_Widget"}}
        }}}
      },
      "post": {
        "operationId": "Budget_CreateWidget",
        "description": "Creates a widget.",
        "requestBody": {"required": true, "content": {
          "application/json": {"schema": {"$ref": "#/components/schemas/Budget_Widget"}}
        }},
        "responses": {"200": {"description": "OK", "content": {
          "application/json": {"schema": {"$ref": "#/components/schemas/Budget_Widget"}}
        }}}
      },
      "delete": {
        "operationId": "Budget_DeleteWidget",
        "responses": {"204": {"description": "Deleted"}}
      },
      "patch": {
        "operationId": "Budget_UpdateWidget",
        "summary": "Update widget",
        "responses": {"204": {"description": "Updated"}}
      }
    }
  },
  "components": {"schemas": {"Budget_Widget": {
    "type": "object", "description": "A widget.",
    "properties": {"name": {"type": "string", "description": "Widget name."}}
  }}}
}`)
	writeTestFile(t, namespaces, "specs:\n  - id: flexera-budget-v1\n    vendor: flexera\n    service: budget\n")
	writeTestFile(t, config, fmt.Sprintf(`package: flexera
output: %q
generate:
  models: true
  client: true
`, input))

	cmd := exec.Command("go", "tool", "oapi-codegen", "-config", config, spec)
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate fixture: %v\n%s", err, output)
	}
	cmd = exec.Command("go", "run", "./cmd/client-docs", "--input", input, "--spec", spec)
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("add fixture documentation: %v\n%s", err, output)
	}
	first, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command("go", "run", "./cmd/client-docs", "--input", input, "--spec", spec)
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("repeat fixture documentation: %v\n%s", err, output)
	}
	second, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("documentation processing is not idempotent")
	}
	if err := run(options{input: input, outputDir: dir, spec: spec, specConfig: namespaces}); err != nil {
		t.Fatal(err)
	}

	files, err := filepath.Glob(filepath.Join(dir, "client_gen_*.go"))
	if err != nil {
		t.Fatal(err)
	}
	docs := map[string]string{}
	for _, path := range files {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Doc != nil {
					docs[decl.Name.Name] = decl.Doc.Text()
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					typeSpec, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					if decl.Doc != nil {
						docs[typeSpec.Name.Name] = decl.Doc.Text()
					}
					switch typ := typeSpec.Type.(type) {
					case *ast.StructType:
						for _, field := range typ.Fields.List {
							if len(field.Names) == 1 && field.Doc != nil {
								docs[typeSpec.Name.Name+"."+field.Names[0].Name] = field.Doc.Text()
							}
						}
					case *ast.InterfaceType:
						for _, field := range typ.Methods.List {
							if len(field.Names) == 1 && field.Doc != nil {
								docs[typeSpec.Name.Name+"."+field.Names[0].Name] = field.Doc.Text()
							}
						}
					}
				}
			}
		}
	}
	for name, want := range map[string][]string{
		"BudgetWidget":                      {"A widget."},
		"BudgetWidget.Name":                 {"Widget name."},
		"BudgetListWidgets":                 {"List widgets", "First line.", "Second line with // text."},
		"NewBudgetListWidgetsRequest":       {"List widgets", "First line."},
		"ClientInterface.BudgetListWidgets": {"List widgets", "First line.", "Second line with // text."},
		"ClientWithResponsesInterface.BudgetListWidgetsWithResponse": {"List widgets", "First line."},
		"BudgetListWidgetsWithResponse":                              {"List widgets", "Second line with // text."},
		"BudgetCreateWidgetWithBody":                                 {"sends the request", "Creates a widget."},
		"BudgetCreateWidget":                                         {"sends the request", "Creates a widget."},
		"NewBudgetCreateWidgetRequest":                               {"NewBudgetCreateWidgetRequest", "Creates a widget."},
		"BudgetDeleteWidget":                                         {"BudgetDeleteWidget sends the request"},
		"ClientInterface.BudgetDeleteWidget":                         {"BudgetDeleteWidget sends the request"},
		"BudgetUpdateWidget":                                         {"BudgetUpdateWidget Update widget"},
		"BudgetUpdateWidgetWithResponse":                             {"BudgetUpdateWidgetWithResponse Update widget"},
		"BudgetCreateWidgetWithResponse":                             {"sends the request", "Creates a widget."},
		"BudgetListWidgetsResponse":                                  {"contains the HTTP response"},
		"BudgetListWidgetsResponse.Body":                             {"raw response body"},
		"BudgetListWidgetsResponse.JSON200":                          {"decoded response"},
	} {
		for _, fragment := range want {
			if !strings.Contains(docs[name], fragment) {
				t.Errorf("%s documentation = %q, want %q", name, docs[name], fragment)
			}
		}
	}
}
