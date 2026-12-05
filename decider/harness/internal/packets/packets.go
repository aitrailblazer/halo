// Package packets defines the JSONL packet schema used by the synthetic
// Form 4 batches (halo/generator-v1, halo/generator-v2-full) and a minimal
// parser for the rendered .md packet files.
//
// The ground-truth record is the machine-readable packet: the generator
// writes one JSON object per line to ground-truth.jsonl. The v1 pilot uses
// 17 keys; v2-full adds 3 (issuer, insider, ticker). Both shapes are
// accepted here; anything else is a schema violation (see SchemaCheck).
package packets

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// CoreKeys are the 17 ground-truth keys present in every batch (v1 and v2).
var CoreKeys = []string{
	"accession", "clustered", "codes", "codes_sorted", "disc_pct",
	"disc_shares", "holdings_base", "knobs", "n_holdings", "n_table1",
	"n_table2", "n_txns", "plan_based", "scenario", "target_text",
	"verdict", "why",
}

// ExtraKeys are the additional ground-truth keys the v2-full generator
// writes (plain issuer/insider/ticker names for collision auditing).
// They are allowed but not required.
var ExtraKeys = []string{"insider", "issuer", "ticker"}

// Verdicts is the closed verdict vocabulary.
var Verdicts = map[string]bool{"SIGNAL": true, "NO SIGNAL": true, "ABSTAIN": true}

// Record is one ground-truth.jsonl row. DiscPct is a pointer because
// packets with no sizing base (e.g. J-only ABSTAINs) record null.
type Record struct {
	Accession    string   `json:"accession"`
	Clustered    bool     `json:"clustered"`
	Codes        []string `json:"codes"`
	CodesSorted  []string `json:"codes_sorted"`
	DiscPct      *float64 `json:"disc_pct"`
	DiscShares   float64  `json:"disc_shares"`
	HoldingsBase float64  `json:"holdings_base"`
	Knobs        []string `json:"knobs"`
	NHoldings    int      `json:"n_holdings"`
	NTable1      int      `json:"n_table1"`
	NTable2      int      `json:"n_table2"`
	NTxns        int      `json:"n_txns"`
	PlanBased    bool     `json:"plan_based"`
	Scenario     string   `json:"scenario"`
	TargetText   string   `json:"target_text"`
	Verdict      string   `json:"verdict"`
	Why          string   `json:"why"`
	// v2-full extras (absent in v1).
	Insider *string `json:"insider,omitempty"`
	Issuer  *string `json:"issuer,omitempty"`
	Ticker  *string `json:"ticker,omitempty"`
}

// ParseRecord parses one JSONL line into a Record.
func ParseRecord(line string) (Record, error) {
	var r Record
	dec := json.NewDecoder(strings.NewReader(line))
	if err := dec.Decode(&r); err != nil {
		return Record{}, fmt.Errorf("packets: bad record: %w", err)
	}
	return r, nil
}

// MarshalRecord renders a Record back to one JSONL line.
func MarshalRecord(r Record) (string, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// KeySet returns the raw top-level key set of one JSONL line.
func KeySet(line string) (map[string]bool, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		return nil, fmt.Errorf("packets: bad JSON: %w", err)
	}
	out := make(map[string]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out, nil
}

// SchemaCheck verifies that one JSONL line carries exactly the corpus
// schema: all CoreKeys present, no keys outside CoreKeys+ExtraKeys, and
// field types/values that decode into Record with a known verdict.
// It returns a list of violation strings; empty means the schema holds.
func SchemaCheck(line string) []string {
	var bad []string
	keys, err := KeySet(line)
	if err != nil {
		return []string{"invalid JSON: " + err.Error()}
	}
	allowed := make(map[string]bool)
	for _, k := range CoreKeys {
		allowed[k] = true
		if !keys[k] {
			bad = append(bad, "missing key: "+k)
		}
	}
	for _, k := range ExtraKeys {
		allowed[k] = true
	}
	for k := range keys {
		if !allowed[k] {
			bad = append(bad, "unknown key: "+k)
		}
	}
	r, err := ParseRecord(line)
	if err != nil {
		return append(bad, "undecodable: "+err.Error())
	}
	if !Verdicts[r.Verdict] {
		bad = append(bad, "unknown verdict: "+r.Verdict)
	}
	if r.Accession == "" {
		bad = append(bad, "empty accession")
	}
	if r.Codes == nil || r.CodesSorted == nil || r.Knobs == nil {
		bad = append(bad, "null list field (codes/codes_sorted/knobs)")
	}
	if !reflect.DeepEqual(append([]string{}, r.CodesSorted...), sortedCopy(r.CodesSorted)) {
		bad = append(bad, "codes_sorted is not sorted")
	}
	return bad
}

func sortedCopy(s []string) []string {
	c := append([]string{}, s...)
	for i := 1; i < len(c); i++ {
		for j := i; j > 0 && c[j] < c[j-1]; j-- {
			c[j], c[j-1] = c[j-1], c[j]
		}
	}
	return c
}

// Packet is a rendered .md packet file: the ACCESSION header line plus
// the flattened filing text. MarshalPacket is byte-exact: it returns the
// original file content, so a parse/marshal round-trip reproduces the
// generator's bytes.
type Packet struct {
	Accession string
	Text      string
}

// ParsePacketFile parses raw .md file content. It validates the ACCESSION
// header line; the body is carried verbatim.
func ParsePacketFile(content string) (Packet, error) {
	nl := strings.Index(content, "\n")
	first := content
	if nl >= 0 {
		first = content[:nl]
	}
	const prefix = "ACCESSION: "
	if !strings.HasPrefix(first, prefix) {
		return Packet{}, fmt.Errorf("packets: first line is not an ACCESSION header: %q", first)
	}
	acc := strings.TrimSpace(strings.TrimPrefix(first, prefix))
	if acc == "" {
		return Packet{}, fmt.Errorf("packets: empty accession in header")
	}
	return Packet{Accession: acc, Text: content}, nil
}

// MarshalPacketFile renders the packet back to file bytes (identity).
func MarshalPacketFile(p Packet) string {
	return p.Text
}
