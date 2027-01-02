package quinttable_test

import (
	"testing"

	"github.com/fujiwara/s3rp/internal/quinttable"
)

func TestModule(t *testing.T) {
	got, err := quinttable.Module("Door", "./door -run TestDoorTable", []quinttable.Step{
		{quinttable.F("from", "open"), quinttable.F("event", "push"), quinttable.F("to", "shut"), quinttable.F("locks", false), quinttable.F("n", 1)},
		{quinttable.F("from", "shut"), quinttable.F("event", "turn"), quinttable.F("to", "shut"), quinttable.F("locks", true), quinttable.F("n", 2)},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `// Code generated from the Go transition table. DO NOT EDIT.
// Regenerate: S3RP_QUINT_UPDATE=1 go test ./door -run TestDoorTable
module DoorTable {
  pure val DoorSteps = Set(
    { from: "open", event: "push", to: "shut", locks: false, n: 1 },
    { from: "shut", event: "turn", to: "shut", locks: true, n: 2 },
  )
}
`
	if string(got) != want {
		t.Errorf("expect:\n%s\ngot:\n%s", want, got)
	}
}

func TestModuleRejects(t *testing.T) {
	for name, steps := range map[string][]quinttable.Step{
		"no steps":              nil,
		"a missing field":       {{quinttable.F("from", "a"), quinttable.F("to", "b")}, {quinttable.F("from", "a")}},
		"another field":         {{quinttable.F("from", "a")}, {quinttable.F("to", "a")}},
		"an unknown type":       {{quinttable.F("from", 1.5)}},
		"a quoted string":       {{quinttable.F("from", `a"b`)}},
		"a string of two lines": {{quinttable.F("from", "a\nb")}},
	} {
		t.Run(name, func(t *testing.T) {
			if out, err := quinttable.Module("X", "./x", steps); err == nil {
				t.Errorf("expect an error, got:\n%s", out)
			}
		})
	}
}
