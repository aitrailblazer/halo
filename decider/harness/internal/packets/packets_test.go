package packets

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// Fixtures: 1 SIGNAL, 1 NO SIGNAL, 1 ABSTAIN-by-design from the v1 pilot.
var fixtureAccessions = []string{
	"0003074675-26-602296", // SIGNAL_SINGLE -> SIGNAL
	"0003001006-26-237334", // PLAN_10B51 -> NO SIGNAL
	"0003018630-26-731531", // J_ONLY -> ABSTAIN
}

func genV1Dir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	dir := filepath.Join(filepath.Dir(file), "..", "..", "..", "generator-v1")
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		t.Fatalf("generator-v1 dir not found at %s: %v", dir, err)
	}
	return dir
}

func fixtureRows(t *testing.T, dir string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "ground-truth.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		r, err := ParseRecord(line)
		if err != nil {
			t.Fatal(err)
		}
		if _, want := fixtureSet()[r.Accession]; want {
			rows[r.Accession] = line
		}
	}
	if len(rows) != len(fixtureAccessions) {
		t.Fatalf("found %d/3 fixture rows", len(rows))
	}
	return rows
}

func fixtureSet() map[string]bool {
	m := map[string]bool{}
	for _, a := range fixtureAccessions {
		m[a] = true
	}
	return m
}

// TestGroundTruthRoundTrip proves the Record schema matches the generator
// packet format: parse -> marshal -> parse must be deep-equal, and the
// schema check must accept all three fixture verdict classes.
func TestGroundTruthRoundTrip(t *testing.T) {
	rows := fixtureRows(t, genV1Dir(t))
	seen := map[string]bool{}
	for _, acc := range fixtureAccessions {
		line := rows[acc]
		if v := SchemaCheck(line); len(v) != 0 {
			t.Fatalf("accession %s schema violations: %v", acc, v)
		}
		r1, err := ParseRecord(line)
		if err != nil {
			t.Fatal(err)
		}
		seen[r1.Verdict] = true
		out, err := MarshalRecord(r1)
		if err != nil {
			t.Fatal(err)
		}
		r2, err := ParseRecord(out)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(r1, r2) {
			t.Fatalf("accession %s: round-trip not deep-equal:\n%#v\n%#v", acc, r1, r2)
		}
	}
	for _, v := range []string{"SIGNAL", "NO SIGNAL", "ABSTAIN"} {
		if !seen[v] {
			t.Fatalf("fixtures do not cover verdict %s", v)
		}
	}
}

// TestPacketFileRoundTrip proves .md packet parsing: the ACCESSION header
// must match the file name and marshal must reproduce the file bytes.
func TestPacketFileRoundTrip(t *testing.T) {
	dir := genV1Dir(t)
	for _, acc := range fixtureAccessions {
		raw, err := os.ReadFile(filepath.Join(dir, "packets", acc+".md"))
		if err != nil {
			t.Fatal(err)
		}
		p, err := ParsePacketFile(string(raw))
		if err != nil {
			t.Fatal(err)
		}
		if p.Accession != acc {
			t.Fatalf("header accession %s != file %s", p.Accession, acc)
		}
		if MarshalPacketFile(p) != string(raw) {
			t.Fatalf("accession %s: marshal is not byte-exact", acc)
		}
	}
}
