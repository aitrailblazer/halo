package eval

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"halo-go-tooling/internal/packets"
	"halo-go-tooling/internal/score"
)

// Fixtures: 1 SIGNAL, 1 NO SIGNAL, 1 ABSTAIN-by-design from the v1 pilot.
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

// fixtureInputs builds an eval-shaped packets JSONL (accession + full
// packet text + label from ground truth) in a temp dir and returns its
// path plus the ground-truth records keyed by accession.
func fixtureInputs(t *testing.T) (packetsPath string, recs map[string]packets.Record) {
	t.Helper()
	genV1 := repoFile(t, "generator-v1")
	raw, err := os.ReadFile(filepath.Join(genV1, "ground-truth.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	recs = map[string]packets.Record{}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		r, err := packets.ParseRecord(line)
		if err != nil {
			t.Fatal(err)
		}
		recs[r.Accession] = r
	}
	var buf strings.Builder
	for _, acc := range fixtureAccessions {
		rec, ok := recs[acc]
		if !ok {
			t.Fatalf("fixture %s not in ground truth", acc)
		}
		text, err := os.ReadFile(filepath.Join(genV1, "packets", acc+".md"))
		if err != nil {
			t.Fatal(err)
		}
		row, err := json.Marshal(map[string]any{
			"accession": acc,
			"text":      string(text),
			"label":     rec.Verdict,
		})
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(row)
		buf.WriteByte('\n')
	}
	path := filepath.Join(t.TempDir(), "packets.jsonl")
	if err := os.WriteFile(path, []byte(buf.String()), 0644); err != nil {
		t.Fatal(err)
	}
	return path, recs
}

var accessionRe = regexp.MustCompile(`PACKET (\S+):`)

// stubEndpoint serves canned claims keyed by packet accession:
//   - fixture[0] (SIGNAL): one clean fenced SIGNAL claim (passes gate).
//   - fixture[1] (NO SIGNAL): first a claim with a wrong share total
//     (fails the gate), then the corrected claim once the request is a
//     recount patch (contains the ORACLE RECOUNT marker).
//   - fixture[2] (ABSTAIN): an unparseable response (abstains).
func stubEndpoint(t *testing.T, recs map[string]packets.Record) *httptest.Server {
	t.Helper()
	claim := func(verdict string, r packets.Record, discShares float64) string {
		b, err := json.Marshal(map[string]any{
			"verdict":     verdict,
			"probability": 0.9,
			"margin":      0.12,
			"facts": map[string]any{
				"codes":            r.CodesSorted,
				"disc_shares":      discShares,
				"amounts_complete": true,
				"plan_mechanics":   r.PlanBased,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		content := ""
		if len(req.Messages) > 0 {
			content = req.Messages[0].Content
		}
		m := accessionRe.FindStringSubmatch(content)
		if m == nil {
			http.Error(w, "no accession in prompt", http.StatusBadRequest)
			return
		}
		acc := m[1]
		rec, ok := recs[acc]
		if !ok {
			http.Error(w, "unknown accession", http.StatusBadRequest)
			return
		}
		reply := ""
		if strings.Contains(content, "ORACLE RECOUNT") {
			reply = claim(rec.Verdict, rec, rec.DiscShares)
		} else {
			switch acc {
			case fixtureAccessions[0]:
				reply = "```json\n" + claim("SIGNAL", rec, rec.DiscShares) + "\n```"
			case fixtureAccessions[1]:
				reply = claim("NO SIGNAL", rec, rec.DiscShares+5000)
			default:
				reply = "I cannot decide from this filing; the table is unclear."
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{"content": reply},
			}},
		})
	}))
}

func testConfig(t *testing.T, packetsPath, endpoint string, seeds int) Config {
	t.Helper()
	return Config{
		PacketsPath: packetsPath,
		Endpoint:    endpoint,
		Model:       "stub",
		Seeds:       seeds,
		OutDir:      t.TempDir(),
		OraclePath:  repoFile(t, "generator-v1", "form4_oracle.py"),
		PromptPath:  repoFile(t, "go-tooling", "prompts", "armf-scaffold-v1.txt"),
		MaxPatch:    5,
		Temperature: 0.0,
		TopP:        1.0,
		MaxTokens:   1024,
	}
}

// TestStubEndpoint exercises the full loop against a canned endpoint:
// one clean pass, one fail-then-patch pass, one unparseable abstain.
func TestStubEndpoint(t *testing.T) {
	packetsPath, recs := fixtureInputs(t)
	srv := stubEndpoint(t, recs)
	defer srv.Close()

	cfg := testConfig(t, packetsPath, srv.URL, 1)
	res, err := Run(cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Packets != 3 {
		t.Fatalf("packets = %d, want 3", res.Packets)
	}
	if res.PooledDecided != 2 || res.PooledAbstained != 1 {
		t.Fatalf("decided/abstained = %d/%d, want 2/1",
			res.PooledDecided, res.PooledAbstained)
	}
	if res.PooledAbstainRate != 1.0/3.0 {
		t.Fatalf("abstain rate = %v, want %v", res.PooledAbstainRate, 1.0/3.0)
	}
	if res.PooledAgreement != 1.0 {
		t.Fatalf("agreement = %v, want 1.0", res.PooledAgreement)
	}
	if res.PooledWrong != 0 {
		t.Fatalf("wrong deliveries = %d, want 0", res.PooledWrong)
	}
	if len(res.GoldSignalsHit) != 1 || res.GoldSignalsHit[0] != fixtureAccessions[0] {
		t.Fatalf("gold signals hit = %v, want [%s]", res.GoldSignalsHit, fixtureAccessions[0])
	}
	if res.FactGateHistogram["disc_shares"] < 1 {
		t.Fatalf("histogram missing disc_shares failure: %v", res.FactGateHistogram)
	}
	// The patch loop must have engaged exactly once: exactly one
	// (packet, seed) needed 2 generations, the rest 1.
	raw, err := os.ReadFile(filepath.Join(cfg.OutDir, "verdicts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	patched, total := 0, 0
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		total++
		var v score.Verdict
		if err := json.Unmarshal([]byte(line), &v); err != nil {
			t.Fatal(err)
		}
		if v.Generations > 1 {
			patched++
			if v.Generations != 2 || v.Accession != fixtureAccessions[1] {
				t.Fatalf("unexpected patched verdict: %+v", v)
			}
			if v.FactGate != "pass_after_patch" {
				t.Fatalf("patched fact_gate = %q, want pass_after_patch", v.FactGate)
			}
		}
	}
	if total != 3 {
		t.Fatalf("verdict rows = %d, want 3", total)
	}
	if patched != 1 {
		t.Fatalf("patch loop engaged %d times, want exactly 1", patched)
	}
}

// TestGoldenFixture runs the 3 sample packets with the stub over 2
// seeds and checks the complete results.json shape.
func TestGoldenFixture(t *testing.T) {
	packetsPath, recs := fixtureInputs(t)
	srv := stubEndpoint(t, recs)
	defer srv.Close()

	cfg := testConfig(t, packetsPath, srv.URL, 2)
	res, err := Run(cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.PerSeed) != 2 {
		t.Fatalf("per_seed entries = %d, want 2", len(res.PerSeed))
	}
	if res.Decoding.Temperature != 0.0 || res.Decoding.TopP != 1.0 ||
		res.Decoding.MaxTokens != 1024 || len(res.Decoding.Seeds) != 2 {
		t.Fatalf("decoding params not recorded: %+v", res.Decoding)
	}
	for _, ps := range res.PerSeed {
		if ps.Decided+ps.Abstained != 3 {
			t.Fatalf("seed %d decided+abstained = %d, want 3", ps.Seed, ps.Decided+ps.Abstained)
		}
		if ps.GoldSignalsHit == nil || ps.FactGateHistogram == nil {
			t.Fatalf("seed %d has nil accounting maps", ps.Seed)
		}
	}
	if res.PooledDecided+res.PooledAbstained != 6 {
		t.Fatalf("pooled decided+abstained = %d, want 6",
			res.PooledDecided+res.PooledAbstained)
	}
	if res.FactGateHistogram == nil || res.GoldSignalsHit == nil {
		t.Fatal("pooled histogram / gold signals hit are nil")
	}
	raw, err := os.ReadFile(filepath.Join(cfg.OutDir, "verdicts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		lines++
		var v score.Verdict
		if err := json.Unmarshal([]byte(line), &v); err != nil {
			t.Fatalf("verdicts.jsonl line %d: %v", lines, err)
		}
		if v.Accession == "" || (v.Verdict != "SIGNAL" && v.Verdict != "NO SIGNAL" && v.Verdict != "ABSTAIN") {
			t.Fatalf("malformed verdict row: %+v", v)
		}
	}
	if lines != 6 {
		t.Fatalf("verdicts.jsonl rows = %d, want 6", lines)
	}
	// results.json must round-trip through the Arm F accounting types.
	reread, err := os.ReadFile(filepath.Join(cfg.OutDir, "results.json"))
	if err != nil {
		t.Fatal(err)
	}
	var back score.Results
	if err := json.Unmarshal(reread, &back); err != nil {
		t.Fatalf("results.json does not match score.Results: %v", err)
	}
	if back.Packets != 3 || back.PooledDecided != res.PooledDecided {
		t.Fatalf("results.json round-trip mismatch: %+v", back)
	}
}

// prodNetAcc is the M-netting packet for the production-shape
// fail-then-patch case below (SIGNAL; P+S gross 51431 nets to 27447).
const prodNetAcc = "0003297807-26-520772"

// prodGrossDiscShares is the P+S gross for prodNetAcc IGNORING the
// M-netting rule (the oracle nets it to 27447). A production claim
// carrying this figure must fail the gate on disc_shares.
const prodGrossDiscShares = 51431.0

// packetsFor builds an eval-shaped packets JSONL for the given
// accessions (packet text from the committed fixtures, gold label
// from ground truth) and returns its path.
func packetsFor(t *testing.T, recs map[string]packets.Record, accessions ...string) string {
	t.Helper()
	var buf strings.Builder
	for _, acc := range accessions {
		rec, ok := recs[acc]
		if !ok {
			t.Fatalf("fixture %s not in ground truth", acc)
		}
		genDir := repoFile(t, "generator-v1")
		text, err := os.ReadFile(filepath.Join(genDir, "packets", acc+".md"))
		if err != nil {
			t.Fatal(err)
		}
		row, err := json.Marshal(map[string]any{
			"accession": acc,
			"text":      string(text),
			"label":     rec.Verdict,
		})
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(row)
		buf.WriteByte('\n')
	}
	path := filepath.Join(t.TempDir(), "packets.jsonl")
	if err := os.WriteFile(path, []byte(buf.String()), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

// loadRecs reads the committed generator-v1 ground truth keyed by accession.
func loadRecs(t *testing.T) map[string]packets.Record {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoFile(t, "generator-v1"), "ground-truth.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	recs := map[string]packets.Record{}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		r, err := packets.ParseRecord(line)
		if err != nil {
			t.Fatal(err)
		}
		recs[r.Accession] = r
	}
	return recs
}

// productionStub serves production-shaped claims keyed by packet:
//   - fixtureAccessions[0] (SIGNAL): one clean production claim with
//     probability/margin extras (passes the gate outright).
//   - prodNetAcc (SIGNAL, M-netting): first a production claim whose
//     disc_shares is the P+S gross ignoring the M-netting rule (fails
//     the gate on disc_shares), then the netted figure on recount.
//   - fixtureAccessions[1] (NO SIGNAL): a v1-shaped facts claim
//     (parses and gates through the facts mapping, schema=v1).
func productionStub(t *testing.T, recs map[string]packets.Record) *httptest.Server {
	t.Helper()
	prod := func(r packets.Record, disc float64, extra map[string]any) string {
		m := map[string]any{
			"accession":   r.Accession,
			"verdict":     r.Verdict,
			"codes":       r.CodesSorted,
			"plan_based":  r.PlanBased,
			"disc_shares": disc,
			"clustered":   r.Clustered,
			"basis":       "graded from the filing packet rows and footnotes",
		}
		for k, v := range extra {
			m[k] = v
		}
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	v1 := func(r packets.Record, disc float64) string {
		b, err := json.Marshal(map[string]any{
			"verdict":     r.Verdict,
			"probability": 0.9,
			"margin":      0.12,
			"facts": map[string]any{
				"codes":            r.CodesSorted,
				"disc_shares":      disc,
				"amounts_complete": true,
				"plan_mechanics":   r.PlanBased,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		content := ""
		if len(req.Messages) > 0 {
			content = req.Messages[0].Content
		}
		m := accessionRe.FindStringSubmatch(content)
		if m == nil {
			http.Error(w, "no accession in prompt", http.StatusBadRequest)
			return
		}
		rec, ok := recs[m[1]]
		if !ok {
			http.Error(w, "unknown accession", http.StatusBadRequest)
			return
		}
		reply := ""
		switch m[1] {
		case fixtureAccessions[0]:
			reply = prod(rec, rec.DiscShares,
				map[string]any{"probability": 0.85, "margin": 0.2})
		case prodNetAcc:
			if strings.Contains(content, "ORACLE RECOUNT") {
				reply = prod(rec, rec.DiscShares, nil)
			} else {
				reply = prod(rec, prodGrossDiscShares, nil)
			}
		case fixtureAccessions[1]:
			reply = v1(rec, rec.DiscShares)
		default:
			http.Error(w, "unknown accession", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{"content": reply},
			}},
		})
	}))
}

// TestProductionClaims runs the full loop against production-shaped
// claims: a clean pass, an M-netting fail-then-patch, and a v1
// compat claim recorded as schema=v1.
func TestProductionClaims(t *testing.T) {
	recs := loadRecs(t)
	if recs[prodNetAcc].DiscShares == prodGrossDiscShares {
		t.Fatalf("netting fixture %s no longer exercises M-netting", prodNetAcc)
	}
	packetsPath := packetsFor(t, recs,
		fixtureAccessions[0], prodNetAcc, fixtureAccessions[1])
	srv := productionStub(t, recs)
	defer srv.Close()

	cfg := testConfig(t, packetsPath, srv.URL, 1)
	cfg.PromptPath = repoFile(t, "go-tooling", "prompts", "armf-production.txt")
	res, err := Run(cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Packets != 3 {
		t.Fatalf("packets = %d, want 3", res.Packets)
	}
	if res.PooledDecided != 3 || res.PooledAbstained != 0 {
		t.Fatalf("decided/abstained = %d/%d, want 3/0",
			res.PooledDecided, res.PooledAbstained)
	}
	if res.PooledAgreement != 1.0 {
		t.Fatalf("agreement = %v, want 1.0", res.PooledAgreement)
	}
	if res.PooledWrong != 0 {
		t.Fatalf("wrong deliveries = %d, want 0", res.PooledWrong)
	}
	if res.FactGateHistogram["disc_shares"] < 1 {
		t.Fatalf("histogram missing disc_shares failure: %v", res.FactGateHistogram)
	}
	raw, err := os.ReadFile(filepath.Join(cfg.OutDir, "verdicts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	byAcc := map[string]score.Verdict{}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var v score.Verdict
		if err := json.Unmarshal([]byte(line), &v); err != nil {
			t.Fatal(err)
		}
		byAcc[v.Accession] = v
	}
	if len(byAcc) != 3 {
		t.Fatalf("verdict rows = %d, want 3", len(byAcc))
	}
	// Clean production pass: schema, clustered, basis and the
	// probability/margin extras all carried through.
	clean := byAcc[fixtureAccessions[0]]
	if clean.FactGate != "pass" || clean.Generations != 1 {
		t.Fatalf("clean claim gate = %q gens = %d, want pass/1", clean.FactGate, clean.Generations)
	}
	if clean.Schema != "production" || clean.Verdict != "SIGNAL" {
		t.Fatalf("clean claim record = %+v, want schema=production verdict=SIGNAL", clean)
	}
	if clean.Clustered != recs[fixtureAccessions[0]].Clustered || clean.ClaimBasis == "" {
		t.Fatalf("clean claim missing clustered/basis: %+v", clean)
	}
	if clean.Probability == nil || *clean.Probability != 0.85 ||
		clean.Margin == nil || *clean.Margin != 0.2 {
		t.Fatalf("clean claim missing probability/margin: %+v", clean)
	}
	// M-netting: gross figure fails disc_shares, netted patch passes.
	netted := byAcc[prodNetAcc]
	if netted.FactGate != "pass_after_patch" || netted.Generations != 2 {
		t.Fatalf("netted claim gate = %q gens = %d, want pass_after_patch/2", netted.FactGate, netted.Generations)
	}
	if netted.Schema != "production" || netted.Verdict != "SIGNAL" {
		t.Fatalf("netted claim record = %+v, want schema=production verdict=SIGNAL", netted)
	}
	if !netted.Clustered || netted.ClaimBasis == "" {
		t.Fatalf("netted claim missing clustered/basis: %+v", netted)
	}
	if netted.Probability != nil || netted.Margin != nil {
		t.Fatalf("netted claim invented probability/margin: %+v", netted)
	}
	// v1 compat: parses and gates through the facts mapping.
	compat := byAcc[fixtureAccessions[1]]
	if compat.FactGate != "pass" || compat.Schema != "v1" || compat.Verdict != "NO SIGNAL" {
		t.Fatalf("v1 compat record = %+v, want pass/v1/NO SIGNAL", compat)
	}
}

func TestExtractClaim(t *testing.T) {
	v1good := `{"verdict":"SIGNAL","probability":0.9,"margin":0.1,` +
		`"facts":{"codes":["S"],"disc_shares":100,"amounts_complete":true,"plan_mechanics":false}}`
	for _, in := range []string{
		v1good,
		"Here is my read.\n```json\n" + v1good + "\n```\nDone.",
		"```\n" + v1good + "\n```",
	} {
		c, ok := ExtractClaim(in)
		if !ok || c.Verdict != "SIGNAL" || c.DiscShares != 100 || c.Schema != "v1" {
			t.Fatalf("ExtractClaim failed on %q: %+v %v", in, c, ok)
		}
		if !c.HasCodes || !c.HasPlanBased || !c.HasDiscShares || c.HasClustered {
			t.Fatalf("ExtractClaim v1 presence flags wrong: %+v", c)
		}
		if c.Probability == nil || *c.Probability != 0.9 || c.Margin == nil || *c.Margin != 0.1 {
			t.Fatalf("ExtractClaim v1 probability/margin not recorded: %+v", c)
		}
	}
	prod := `{"accession":"0003074675-26-602296","verdict":"SIGNAL",` +
		`"codes":["A","F","G","L","P","U","X"],"plan_based":false,` +
		`"disc_shares":5064,"clustered":false,"basis":"one P trade, small base"}`
	for _, in := range []string{
		prod,
		"```json\n" + prod + "\n```",
	} {
		c, ok := ExtractClaim(in)
		if !ok || c.Schema != "production" || c.Verdict != "SIGNAL" {
			t.Fatalf("ExtractClaim failed on %q: %+v %v", in, c, ok)
		}
		if !c.HasCodes || !c.HasPlanBased || !c.HasDiscShares || !c.HasClustered {
			t.Fatalf("ExtractClaim production presence flags wrong: %+v", c)
		}
		if c.Accession != "0003074675-26-602296" || c.ClaimBasis == "" {
			t.Fatalf("ExtractClaim production accession/basis not carried: %+v", c)
		}
		if c.Probability != nil || c.Margin != nil {
			t.Fatalf("ExtractClaim invented probability/margin: %+v", c)
		}
	}
	// probability/margin are optional extras on the production shape:
	// recorded when present, never required.
	c, ok := ExtractClaim(`{"verdict":"NO SIGNAL","codes":[],"plan_based":true,` +
		`"disc_shares":0,"clustered":false,"basis":"plan","probability":0.2,"margin":0.05}`)
	if !ok || c.Probability == nil || *c.Probability != 0.2 || c.Margin == nil || *c.Margin != 0.05 {
		t.Fatalf("ExtractClaim dropped optional probability/margin: %+v %v", c, ok)
	}
	for _, in := range []string{
		"",
		"no json here at all",
		`{"verdict":"MAYBE","probability":0.5,"margin":0,"facts":{}}`,
		`{"verdict":42}`,
		`{"codes":["S"],"plan_based":false}`,
	} {
		if _, ok := ExtractClaim(in); ok {
			t.Fatalf("ExtractClaim accepted %q", in)
		}
	}
}
