// Package score holds the Arm F accounting types for decider-eval
// (SPEC 3.1). Types only in Phase 1+2; the eval loop and the recount
// patch discipline land in Phase 3.
package score

// DecodingParams records the fixed decoding parameters so the same
// command on the same endpoint reproduces the same accounting shape.
type DecodingParams struct {
	Temperature float64 `json:"temperature"`
	TopP        float64 `json:"top_p"`
	MaxTokens   int     `json:"max_tokens"`
	Seeds       []int   `json:"seeds"`
}

// Verdict is one packet's decided outcome for one seed. Schema names
// the claim shape that produced it ("production" or "v1"); Clustered
// and ClaimBasis carry the claim's own clustered and basis fields
// through to verdicts.jsonl; Probability and Margin record the claim's
// optional probability/margin when present (never gated, never
// accounted). Basis keeps the gate evidence (claim JSON on pass,
// oracle fails on fact failure, error text on endpoint error).
type Verdict struct {
	Accession   string   `json:"accession"`
	Seed        int      `json:"seed"`
	Verdict     string   `json:"verdict"` // SIGNAL, NO SIGNAL, ABSTAIN
	FactGate    string   `json:"fact_gate"`
	Basis       string   `json:"basis"`
	Generations int      `json:"generations"` // recount patch generations used
	Schema      string   `json:"schema"`
	Clustered   bool     `json:"clustered"`
	ClaimBasis  string   `json:"claim_basis"`
	Probability *float64 `json:"probability,omitempty"`
	Margin      *float64 `json:"margin,omitempty"`
}

// SeedAccounting is the Arm F accounting for one seed.
type SeedAccounting struct {
	Seed               int            `json:"seed"`
	Decided            int            `json:"decided"`
	Abstained          int            `json:"abstained"`
	AbstainRate        float64        `json:"abstain_rate"`
	AgreementOnDecided float64        `json:"agreement_on_decided"`
	WrongDeliveries    int            `json:"wrong_deliveries"`
	GoldSignalsHit     []string       `json:"gold_signals_hit"`
	FactGateHistogram  map[string]int `json:"fact_gate_histogram"`
}

// Results is the machine-readable accounting written to results.json.
// Metric failures are data, not exit failures: exit code 0 means the run
// completed, whatever the numbers say.
type Results struct {
	Packets           int              `json:"packets"`
	Decoding          DecodingParams   `json:"decoding"`
	PerSeed           []SeedAccounting `json:"per_seed"`
	PooledDecided     int              `json:"pooled_decided"`
	PooledAbstained   int              `json:"pooled_abstained"`
	PooledAbstainRate float64          `json:"pooled_abstain_rate"`
	PooledAgreement   float64          `json:"pooled_agreement_on_decided"`
	PooledWrong       int              `json:"pooled_wrong_deliveries"`
	GoldSignalsHit    []string         `json:"gold_signals_hit"`
	FactGateHistogram map[string]int   `json:"fact_gate_histogram"`
}
