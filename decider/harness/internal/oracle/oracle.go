// Package oracle is a batch client for form4_oracle.py (the single source
// of truth for fact checking). It runs the UNMODIFIED oracle module as a
// subprocess over JSONL on stdin/stdout: Go streams {accession, text,
// codes_sorted, plan_based, disc_shares, clustered} lines in, and the
// driver calls the oracle's own parse_packet, check_claim and rule_verdict
// and streams one result line per packet out.
//
// No oracle logic is reimplemented in Go: the 1%-or-1-share tolerance and
// the verdict rules execute inside the oracle module. Go only compares the
// oracle's outputs against sampled ground truth.
//
// Rationale for the stdio shim: the oracle's native CLI (--packets-dir /
// --accessions / --out) reports plan_10b5_1 but not the plan_mechanics or
// amounts_complete facts the round-trip check needs (ESPP packets are
// plan-based without a 10b5-1 mention). The shim imports the same file and
// exposes the same functions over pipes; the oracle file itself is never
// edited or copied.
package oracle

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
)

// Request is one packet's round-trip claim, built from its sampled ground
// truth row: the facts the oracle must recover from the packet text.
type Request struct {
	Accession   string   `json:"accession"`
	Text        string   `json:"text"`
	CodesSorted []string `json:"codes_sorted"`
	PlanBased   bool     `json:"plan_based"`
	DiscShares  float64  `json:"disc_shares"`
	Clustered   bool     `json:"clustered"`
}

// Result is the oracle's verdict on one packet, computed by the oracle
// module itself. Fails is the oracle's own check_claim output: empty
// means the packet text reproduces the sampled facts.
type Result struct {
	Accession           string   `json:"accession"`
	OracleVerdict       string   `json:"oracle_verdict"`
	OracleWhy           string   `json:"oracle_why"`
	Fails               []string `json:"fails"`
	ParseOK             bool     `json:"parse_ok"`
	AmountsComplete     bool     `json:"amounts_complete"`
	OracleCodes         []string `json:"oracle_codes"`
	OracleDiscShares    float64  `json:"oracle_disc_shares"`
	OracleClustered     bool     `json:"oracle_clustered"`
	OraclePlanMechanics bool     `json:"oracle_plan_mechanics"`
}

// driver is a thin stdio wrapper executed by the subprocess Python. It
// takes the oracle path as argv[1] and imports it by location, so the
// caller can point at any committed copy (v1 or v2-full; they are
// byte-identical).
const driver = `
import importlib.util, json, sys
spec = importlib.util.spec_from_file_location("form4_oracle", sys.argv[1])
mod = importlib.util.module_from_spec(spec)
spec.loader.exec_module(mod)
for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    req = json.loads(line)
    facts = mod.parse_packet(req["text"])
    fails = mod.check_claim(facts, {
        "codes": req["codes_sorted"],
        "plan_based": req["plan_based"],
        "disc_shares": req["disc_shares"],
        "clustered": req["clustered"],
    })
    verdict, why = mod.rule_verdict(facts)
    sys.stdout.write(json.dumps({
        "accession": req["accession"],
        "oracle_verdict": verdict,
        "oracle_why": why,
        "fails": fails,
        "parse_ok": facts["parse_ok"],
        "amounts_complete": facts["amounts_complete"],
        "oracle_codes": facts["codes"],
        "oracle_disc_shares": facts["disc_shares"],
        "oracle_clustered": facts["clustered"],
        "oracle_plan_mechanics": facts["plan_mechanics"],
    }) + "\n")
sys.stdout.flush()
`

// ParseResult is the oracle's own parse of one packet: the facts a
// --real companion row's completion is built from. Verdict and Why come
// from the oracle's rule_verdict over those same parsed facts, so a real
// row's training target never touches a gold label.
type ParseResult struct {
	Accession       string   `json:"accession"`
	CodesInOrder    []string `json:"codes_in_order"`
	CodesSorted     []string `json:"codes_sorted"`
	PlanBased       bool     `json:"plan_based"`
	DiscShares      float64  `json:"disc_shares"`
	Clustered       bool     `json:"clustered"`
	Verdict         string   `json:"verdict"`
	Why             string   `json:"why"`
	ParseOK         bool     `json:"parse_ok"`
	AmountsComplete bool     `json:"amounts_complete"`
}

// parseDriver streams {accession, text} lines in and streams one
// ParseResult per packet out, using only the oracle module's own
// parse_packet and rule_verdict. CodesInOrder follows the oracle's own
// transaction order (packet order); CodesSorted is its sorted codes.
const parseDriver = `
import importlib.util, json, sys
spec = importlib.util.spec_from_file_location("form4_oracle", sys.argv[1])
mod = importlib.util.module_from_spec(spec)
spec.loader.exec_module(mod)
for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    req = json.loads(line)
    facts = mod.parse_packet(req["text"])
    verdict, why = mod.rule_verdict(facts)
    sys.stdout.write(json.dumps({
        "accession": req["accession"],
        "codes_in_order": [t["code"] for t in facts["txns"]],
        "codes_sorted": facts["codes"],
        "plan_based": facts["plan_mechanics"],
        "disc_shares": facts["disc_shares"],
        "clustered": facts["clustered"],
        "verdict": verdict,
        "why": why,
        "parse_ok": facts["parse_ok"],
        "amounts_complete": facts["amounts_complete"],
    }) + "\n")
sys.stdout.flush()
`

// Parse runs the oracle's own parse_packet + rule_verdict over texts in
// one subprocess and returns one ParseResult per packet, in input order.
func Parse(oraclePath string, accessions, texts []string) ([]ParseResult, error) {
	if len(accessions) != len(texts) {
		return nil, fmt.Errorf("oracle: accessions/texts length mismatch: %d vs %d", len(accessions), len(texts))
	}
	if len(accessions) == 0 {
		return nil, nil
	}
	var stdin bytes.Buffer
	for i := range accessions {
		b, err := json.Marshal(map[string]string{"accession": accessions[i], "text": texts[i]})
		if err != nil {
			return nil, fmt.Errorf("oracle: encode parse request: %w", err)
		}
		stdin.Write(b)
		stdin.WriteByte('\n')
	}
	cmd := exec.Command(Python, "-c", parseDriver, oraclePath)
	cmd.Stdin = &stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("oracle: parse subprocess failed: %v: %s", err, stderr.String())
	}
	var out []ParseResult
	sc := bufio.NewScanner(&stdout)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var r ParseResult
		if err := json.Unmarshal(line, &r); err != nil {
			return nil, fmt.Errorf("oracle: bad parse result line: %w", err)
		}
		out = append(out, r)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("oracle: read parse results: %w", err)
	}
	if len(out) != len(accessions) {
		return nil, fmt.Errorf("oracle: got %d parse results for %d requests: %s", len(out), len(accessions), stderr.String())
	}
	return out, nil
}

// Python is the interpreter used to run the oracle (stdlib only).
var Python = "python3"

// Check runs the oracle over reqs in one subprocess and returns one
// Result per request, in input order.
func Check(oraclePath string, reqs []Request) ([]Result, error) {
	if len(reqs) == 0 {
		return nil, nil
	}
	var stdin bytes.Buffer
	for _, r := range reqs {
		b, err := json.Marshal(r)
		if err != nil {
			return nil, fmt.Errorf("oracle: encode request: %w", err)
		}
		stdin.Write(b)
		stdin.WriteByte('\n')
	}
	cmd := exec.Command(Python, "-c", driver, oraclePath)
	cmd.Stdin = &stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("oracle: subprocess failed: %v: %s", err, stderr.String())
	}
	var out []Result
	sc := bufio.NewScanner(&stdout)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var r Result
		if err := json.Unmarshal(line, &r); err != nil {
			return nil, fmt.Errorf("oracle: bad result line: %w", err)
		}
		if r.Fails == nil {
			r.Fails = []string{}
		}
		out = append(out, r)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("oracle: read results: %w", err)
	}
	if len(out) != len(reqs) {
		return nil, fmt.Errorf("oracle: got %d results for %d requests: %s", len(out), len(reqs), stderr.String())
	}
	return out, nil
}
