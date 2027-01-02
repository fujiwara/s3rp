// Package quinttable writes a Go transition table as a Quint module in
// quint/, so that the specification that is model-checked reads the very
// table the Go code runs on. A test in the table's package renders it and
// compares the result with the module in the tree (Check), as the other
// generated files are held.
package quinttable

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Field is one field of a step: a string, a bool or an int.
type Field struct {
	Name  string
	Value any
}

// Step is one row of a table: what an event does in a state. Every step of
// a table has the same fields, in the same order.
type Step []Field

// F is a Field.
func F(name string, value any) Field { return Field{Name: name, Value: value} }

// validate holds the steps to one shape: at least one, and every one with
// the fields of the first, in its order.
func validate(name string, steps []Step) error {
	if len(steps) == 0 {
		return fmt.Errorf("%s: no steps", name)
	}
	for i, step := range steps {
		if len(step) != len(steps[0]) {
			return fmt.Errorf("%s: step %d has %d fields, the first has %d", name, i, len(step), len(steps[0]))
		}
		for j, f := range step {
			if f.Name != steps[0][j].Name {
				return fmt.Errorf("%s: step %d has the field %q where the first has %q", name, i, f.Name, steps[0][j].Name)
			}
		}
	}
	return nil
}

// literal writes a field's value.
func literal(b *bytes.Buffer, name string, i int, f Field) error {
	switch v := f.Value.(type) {
	case string:
		if strings.ContainsAny(v, "\"\\\n") {
			return fmt.Errorf("%s: step %d: %q cannot be written as a string", name, i, v)
		}
		fmt.Fprintf(b, "%q", v)
	case bool:
		fmt.Fprint(b, v)
	case int:
		fmt.Fprint(b, v)
	default:
		return fmt.Errorf("%s: step %d: field %s is a %T", name, i, f.Name, f.Value)
	}
	return nil
}

// Module renders the steps as the Quint module <name>Table, which defines
// the set of records <name>Steps. test is the test that holds the module to
// the Go table, named in the header for whoever finds it stale.
func Module(name, test string, steps []Step) ([]byte, error) {
	if err := validate(name, steps); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.WriteString("// Code generated from the Go transition table. DO NOT EDIT.\n")
	fmt.Fprintf(&b, "// Regenerate: S3RP_QUINT_UPDATE=1 go test %s\n", test)
	fmt.Fprintf(&b, "module %sTable {\n  pure val %sSteps = Set(\n", name, name)
	for i, step := range steps {
		b.WriteString("    { ")
		for j, f := range step {
			if j > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s: ", f.Name)
			if err := literal(&b, name, i, f); err != nil {
				return nil, err
			}
		}
		b.WriteString(" },\n")
	}
	b.WriteString("  )\n}\n")
	return b.Bytes(), nil
}

// Check holds quint/<name>Table.qnt to the steps: it fails when the module
// in the tree is not what the steps render to, and writes it instead when
// S3RP_QUINT_UPDATE is set. test is the go test invocation that runs it, as
// one would type it after "go test".
func Check(t *testing.T, name, test string, steps []Step) {
	t.Helper()
	want, err := Module(name, test, steps)
	if err != nil {
		t.Fatal(err)
	}
	root, err := repoRoot()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "quint", name+"Table.qnt")
	if os.Getenv("S3RP_QUINT_UPDATE") != "" {
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s is stale: the Go table changed, so the specification that reads it must be checked again.\n"+
			"Run S3RP_QUINT_UPDATE=1 go test %s, then goint check in quint/.\nwant:\n%s\ngot:\n%s", path, test, want, got)
	}
}

// repoRoot is the root of the repository the test runs in.
func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no go.mod above the working directory")
		}
		dir = parent
	}
}
