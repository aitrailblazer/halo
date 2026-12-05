package oracle

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"halo-go-tooling/internal/packets"
)

var fixtureAccessions = []string{
	"0003074675-26-602296", // SIGNAL
	"0003001006-26-237334", // NO SIGNAL
	"0003018630-26-731531", // ABSTAIN
}

func repoFile(t *testing.T, elems ...string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	p := filepath.Join(append([]string{filepath.Dir(file), "..", "..", ".."}, elems...)...)
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("missing %s: %v", p, err)
	}
	return p
}

// TestOracleMatchesGroundTruth feeds the 3 fixtures through the real
// oracle subprocess and requires the oracle's verdicts to equal the
// sampled ground truth (empty check_claim fails, parse clean, same
// verdict).
func TestOracleMatchesGroundTruth(t *testing.T) {
	genV1 := repoFile(t, "generator-v1")
	oraclePath := filepath.Join(genV1, "form4_oracle.py")
	raw, err := os.ReadFile(filepath.Join(genV1, "ground-truth.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]packets.Record{}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		r, err := packets.ParseRecord(line)
		if err != nil {
			t.Fatal(err)
		}
		want[r.Accession] = r
	}
	var reqs []Request
	for _, acc := range fixtureAccessions {
		rec, ok := want[acc]
		if !ok {
			t.Fatalf("fixture %s not in ground truth", acc)
		}
		text, err := os.ReadFile(filepath.Join(genV1, "packets", acc+".md"))
		if err != nil {
			t.Fatal(err)
		}
		reqs = append(reqs, Request{
			Accession:   acc,
			Text:        string(text),
			CodesSorted: rec.CodesSorted,
			PlanBased:   rec.PlanBased,
			DiscShares:  rec.DiscShares,
			Clustered:   rec.Clustered,
		})
	}
	got, err := Check(oraclePath, reqs)
	if err != nil {
		t.Fatal(err)
	}
	for i, res := range got {
		rec := want[fixtureAccessions[i]]
		if res.Accession != rec.Accession {
			t.Fatalf("result %d accession %s != %s", i, res.Accession, rec.Accession)
		}
		if len(res.Fails) != 0 {
			t.Fatalf("accession %s oracle check_claim fails: %v", res.Accession, res.Fails)
		}
		if !res.ParseOK || !res.AmountsComplete {
			t.Fatalf("accession %s not clean: parse_ok=%v amounts_complete=%v",
				res.Accession, res.ParseOK, res.AmountsComplete)
		}
		if res.OracleVerdict != rec.Verdict {
			t.Fatalf("accession %s oracle verdict %s != ground truth %s (%s)",
				res.Accession, res.OracleVerdict, rec.Verdict, res.OracleWhy)
		}
	}
}
