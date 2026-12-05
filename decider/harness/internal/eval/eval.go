// Package eval is the decider-eval engine (SPEC 3.1): it drives an
// OpenAI-compatible chat endpoint over eval packets, gates each JSON
// claim through the fact oracle, runs the recount patch loop on fact
// failure, and writes the Arm F accounting (results.json +
// verdicts.jsonl).
//
// The oracle is never reimplemented here: claims are checked with the
// internal/oracle batch client against the UNMODIFIED form4_oracle.py,
// which remains the single source of truth for fact checking.
package eval

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"halo-go-tooling/internal/oracle"
	"halo-go-tooling/internal/score"
)

// Config is the full Phase 3 flag set (SPEC 3.1).
type Config struct {
	PacketsPath string
	Endpoint    string
	Model       string
	Seeds       int
	OutDir      string
	OraclePath  string
	PromptPath  string
	MaxPatch    int
	Temperature float64
	TopP        float64
	MaxTokens   int
	HTTPTimeout time.Duration
}

// Packet is one eval row: the packet text plus its gold label. The
// locked eval format carries the label in the row itself; rows without
// a label are scored as unlabeled (counted, excluded from agreement).
// Ground-truth-shaped rows (verdict/target_text) are accepted too so
// the committed generator fixtures can serve as eval-shaped input.
type Packet struct {
	Accession string
	Text      string
	Label     string // "" means unlabeled
}

// LoadPackets reads the --packets JSONL file. Each line must carry an
// accession and packet text ("text", falling back to "target_text");
// the gold label is read from "label", falling back to "verdict".
func LoadPackets(path string) ([]Packet, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("eval: open packets: %w", err)
	}
	defer f.Close()
	var out []Packet
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(line, &m); err != nil {
			return nil, fmt.Errorf("eval: packets line %d: bad JSON: %w", lineNo, err)
		}
		var p Packet
		if err := json.Unmarshal(m["accession"], &p.Accession); err != nil || p.Accession == "" {
			return nil, fmt.Errorf("eval: packets line %d: missing accession", lineNo)
		}
		if raw, ok := m["text"]; ok {
			if err := json.Unmarshal(raw, &p.Text); err != nil {
				return nil, fmt.Errorf("eval: packets line %d: bad text: %w", lineNo, err)
			}
		} else if raw, ok := m["target_text"]; ok {
			if err := json.Unmarshal(raw, &p.Text); err != nil {
				return nil, fmt.Errorf("eval: packets line %d: bad target_text: %w", lineNo, err)
			}
		} else {
			return nil, fmt.Errorf("eval: packets line %d: missing text (accession %s)", lineNo, p.Accession)
		}
		if raw, ok := m["label"]; ok {
			_ = json.Unmarshal(raw, &p.Label)
		} else if raw, ok := m["verdict"]; ok {
			_ = json.Unmarshal(raw, &p.Label)
		}
		p.Label = strings.ToUpper(strings.TrimSpace(p.Label))
		out = append(out, p)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("eval: read packets: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("eval: no packets in %s", path)
	}
	return out, nil
}

// Claim is the model's structured output: ONE JSON object per
// generation. The production scaffold shape is primary: top-level
// accession, verdict, codes, plan_based, disc_shares, clustered,
// basis. probability and margin are optional extras: recorded when
// present, never required, never gated, never accounted. The
// superseded v1 shape (verdict plus a facts object carrying codes,
// disc_shares, amounts_complete, plan_mechanics) is still accepted
// for compatibility and recorded as schema "v1".
type Claim struct {
	Schema        string // "production" or "v1"
	Accession     string
	Verdict       string
	Codes         []string
	HasCodes      bool
	PlanBased     bool
	HasPlanBased  bool
	DiscShares    float64
	HasDiscShares bool
	Clustered     bool
	HasClustered  bool
	ClaimBasis    string
	Probability   *float64
	Margin        *float64
}

// ClaimFacts is the superseded v1 claim envelope (kept for parsing
// compatibility only): the facts object the v1 scaffold asked for.
// Its plan_mechanics maps onto the oracle gate's plan fact, exactly
// as the production plan_based does.
type ClaimFacts struct {
	Codes           []string `json:"codes"`
	DiscShares      float64  `json:"disc_shares"`
	AmountsComplete bool     `json:"amounts_complete"`
	PlanMechanics   bool     `json:"plan_mechanics"`
}

// ExtractClaim pulls the JSON claim out of a generation, tolerating
// ```json code fences and surrounding prose. The second return is false
// when no parseable JSON object is present or the verdict is outside
// the closed vocabulary. A top-level "facts" object selects the v1
// mapping; otherwise the production top-level shape applies.
func ExtractClaim(content string) (Claim, bool) {
	body := strings.TrimSpace(content)
	if i := strings.Index(body, "```"); i >= 0 {
		rest := body[i+3:]
		if nl := strings.Index(rest, "\n"); nl >= 0 {
			rest = rest[nl+1:]
		}
		if j := strings.Index(rest, "```"); j >= 0 {
			body = rest[:j]
		} else {
			body = rest
		}
	}
	start := strings.Index(body, "{")
	end := strings.LastIndex(body, "}")
	if start < 0 || end <= start {
		return Claim{}, false
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body[start:end+1]), &raw); err != nil {
		return Claim{}, false
	}
	var c Claim
	decode := func(key string, dst any) bool {
		b, ok := raw[key]
		if !ok {
			return false
		}
		if err := json.Unmarshal(b, dst); err != nil {
			return false
		}
		return true
	}
	if factsRaw, ok := raw["facts"]; ok {
		var f ClaimFacts
		if err := json.Unmarshal(factsRaw, &f); err != nil {
			return Claim{}, false
		}
		c.Schema = "v1"
		c.Codes = f.Codes
		c.HasCodes = true
		c.PlanBased = f.PlanMechanics
		c.HasPlanBased = true
		c.DiscShares = f.DiscShares
		c.HasDiscShares = true
		// v1 carries no clustered field: leave HasClustered false so
		// the gate does not check what the claim never stated.
	} else {
		c.Schema = "production"
		if decode("codes", &c.Codes) {
			c.HasCodes = true
		}
		if decode("plan_based", &c.PlanBased) {
			c.HasPlanBased = true
		}
		if decode("disc_shares", &c.DiscShares) {
			c.HasDiscShares = true
		}
		if decode("clustered", &c.Clustered) {
			c.HasClustered = true
		}
		_ = decode("basis", &c.ClaimBasis)
		_ = decode("accession", &c.Accession)
	}
	var prob float64
	if decode("probability", &prob) {
		c.Probability = &prob
	}
	var margin float64
	if decode("margin", &margin) {
		c.Margin = &margin
	}
	if err := json.Unmarshal(raw["verdict"], &c.Verdict); err != nil {
		return Claim{}, false
	}
	c.Verdict = strings.ToUpper(strings.TrimSpace(c.Verdict))
	switch c.Verdict {
	case "SIGNAL", "NO SIGNAL", "ABSTAIN":
	default:
		return Claim{}, false
	}
	if c.Codes == nil {
		c.Codes = []string{}
	}
	return c, true
}

// failureCode reduces an oracle failure string ("codes: claimed ...,
// packet has ...") to its histogram key (the fact name before ":").
// Strings without a colon are kept whole so new oracle codes surface
// instead of collapsing into one bucket.
func failureCode(fail string) string {
	if i := strings.Index(fail, ":"); i > 0 {
		return strings.TrimSpace(fail[:i])
	}
	return strings.TrimSpace(fail)
}

// chatRequest is the OpenAI-compatible chat completions body.
type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
	TopP        float64       `json:"top_p"`
	MaxTokens   int           `json:"max_tokens"`
	Seed        int           `json:"seed"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// generate POSTs one completion and returns the assistant content.
// Tolerates both message.content (chat) and text (legacy) shapes.
func generate(client *http.Client, endpoint, model, prompt string, temperature, topP float64, maxTokens, seed int) (string, error) {
	body, err := json.Marshal(chatRequest{
		Model:       model,
		Messages:    []chatMessage{{Role: "user", Content: prompt}},
		Temperature: temperature,
		TopP:        topP,
		MaxTokens:   maxTokens,
		Seed:        seed,
	})
	if err != nil {
		return "", err
	}
	resp, err := client.Post(endpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("eval: POST %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", fmt.Errorf("eval: read endpoint response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("eval: endpoint status %s: %s", resp.Status, strings.TrimSpace(string(raw)))
	}
	var env struct {
		Choices []struct {
			Message *struct {
				Content string `json:"content"`
			} `json:"message"`
			Text string `json:"text"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return "", fmt.Errorf("eval: bad endpoint JSON: %w", err)
	}
	if len(env.Choices) == 0 {
		return "", fmt.Errorf("eval: endpoint returned no choices")
	}
	if env.Choices[0].Message != nil && env.Choices[0].Message.Content != "" {
		return env.Choices[0].Message.Content, nil
	}
	if env.Choices[0].Text != "" {
		return env.Choices[0].Text, nil
	}
	return "", fmt.Errorf("eval: endpoint choice carried no content")
}

// gateClaim runs one claim through the oracle batch client. It returns
// the oracle result; result.Fails empty means the basis checks out.
// The production plan_based maps onto the gate's plan fact, and the
// claim's clustered rides through the same request, so a wrong
// clustered value fails the gate under the "clustered" histogram key
// like any other fact. Facts the claim never stated (v1 has no
// clustered; either shape may omit a key) are not checked: their
// failures are filtered here in the eval layer, matching the oracle's
// own all-optional-except-verdict claim contract. The oracle module
// itself is untouched.
func gateClaim(oraclePath string, p Packet, c Claim) (oracle.Result, error) {
	res, err := oracle.Check(oraclePath, []oracle.Request{{
		Accession:   p.Accession,
		Text:        p.Text,
		CodesSorted: append([]string{}, c.Codes...),
		PlanBased:   c.PlanBased,
		DiscShares:  c.DiscShares,
		Clustered:   c.Clustered,
	}})
	if err != nil {
		return oracle.Result{}, err
	}
	r := res[0]
	if len(r.Fails) == 0 {
		return r, nil
	}
	present := map[string]bool{
		"codes":       c.HasCodes,
		"plan_based":  c.HasPlanBased,
		"disc_shares": c.HasDiscShares,
		"clustered":   c.HasClustered,
	}
	kept := []string{}
	for _, f := range r.Fails {
		if p, ok := present[failureCode(f)]; ok && !p {
			continue
		}
		kept = append(kept, f)
	}
	r.Fails = kept
	return r, nil
}

// PromptFor builds the generation prompt: the scaffold plus the packet.
// It is the single constructor both the eval engine and the SFT dataset
// builder use, so a training prompt is byte-identical to the production
// inference prompt for the same packet.
func PromptFor(scaffold, accession, text string) string {
	return promptFor(scaffold, Packet{Accession: accession, Text: text})
}

// promptFor builds the generation prompt: the scaffold plus the packet.
func promptFor(scaffold string, p Packet) string {
	return scaffold + "\n\nPACKET " + p.Accession + ":\n" + p.Text +
		"\n\nReturn ONE JSON claim object and nothing else."
}

// patchPromptFor builds a recount prompt: the scaffold plus the packet
// plus the oracle's failure codes and the row-by-row discipline.
func patchPromptFor(scaffold string, p Packet, prev string, fails []string, attempt int) string {
	return scaffold + "\n\nPACKET " + p.Accession + ":\n" + p.Text +
		fmt.Sprintf("\n\nORACLE RECOUNT (attempt %d): your previous claim failed fact verification:", attempt) +
		"\n- " + strings.Join(fails, "\n- ") +
		"\nYour previous claim: " + prev +
		"\nList the transaction rows one by one before restating any totals, " +
		"then return ONE corrected JSON claim object and nothing else."
}

// stampClaim carries the claim's own fields through to the per-claim
// record: schema, clustered, the basis sentence, and the optional
// probability/margin (recorded only; they play no part in gating or
// accounting).
func stampClaim(v *score.Verdict, c Claim) {
	v.Schema = c.Schema
	v.Clustered = c.Clustered
	v.ClaimBasis = c.ClaimBasis
	v.Probability = c.Probability
	v.Margin = c.Margin
}

// seedVerdict runs one (packet, seed): one generation, oracle gate, and
// the recount patch loop (total generations capped at maxPatch per
// SPEC 3.1). A claim that never passes the gate is an ABSTAIN. Every
// observed gate failure code is recorded into hist.
func seedVerdict(client *http.Client, cfg Config, scaffold string, p Packet, seed int, hist map[string]int) score.Verdict {
	v := score.Verdict{Accession: p.Accession, Seed: seed, Verdict: "ABSTAIN", FactGate: "abstain_unparseable", Generations: 1}
	content, err := generate(client, cfg.Endpoint, cfg.Model, promptFor(scaffold, p), cfg.Temperature, cfg.TopP, cfg.MaxTokens, seed)
	if err != nil {
		v.FactGate = "abstain_error"
		v.Basis = err.Error()
		return v
	}
	claim, ok := ExtractClaim(content)
	if !ok {
		hist["unparseable"]++
		return v
	}
	stampClaim(&v, claim)
	prev, _ := json.Marshal(claim)
	maxGen := cfg.MaxPatch
	if maxGen < 1 {
		maxGen = 1
	}
	for gen := 1; gen <= maxGen; gen++ {
		v.Generations = gen
		res, err := gateClaim(cfg.OraclePath, p, claim)
		if err != nil {
			v.FactGate = "abstain_error"
			v.Basis = err.Error()
			return v
		}
		if len(res.Fails) == 0 {
			v.Verdict = claim.Verdict
			v.Basis = string(prev)
			if gen == 1 {
				v.FactGate = "pass"
			} else {
				v.FactGate = "pass_after_patch"
			}
			return v
		}
		seen := map[string]bool{}
		for _, f := range res.Fails {
			code := failureCode(f)
			if !seen[code] {
				hist[code]++
				seen[code] = true
			}
		}
		if gen == maxGen {
			v.FactGate = "abstain_fact_fail"
			v.Basis = strings.Join(res.Fails, "; ")
			return v
		}
		content, err = generate(client, cfg.Endpoint, cfg.Model,
			patchPromptFor(scaffold, p, string(prev), res.Fails, gen),
			cfg.Temperature, cfg.TopP, cfg.MaxTokens, seed)
		if err != nil {
			v.FactGate = "abstain_error"
			v.Basis = err.Error()
			return v
		}
		next, ok := ExtractClaim(content)
		if !ok {
			hist["unparseable"]++
			v.Generations = gen + 1
			v.FactGate = "abstain_unparseable"
			v.Basis = ""
			return v
		}
		claim = next
		stampClaim(&v, claim)
		prev, _ = json.Marshal(claim)
	}
	v.FactGate = "abstain_fact_fail"
	return v
}

// Run executes the full eval: every packet for every seed, then writes
// results.json and verdicts.jsonl into OutDir. It returns nil (exit 0)
// whenever the run completes, whatever the metric values say.
func Run(cfg Config) (score.Results, error) {
	if cfg.PacketsPath == "" || cfg.Endpoint == "" || cfg.OutDir == "" || cfg.OraclePath == "" || cfg.PromptPath == "" {
		return score.Results{}, fmt.Errorf("eval: --packets, --endpoint, --out, --oracle and --prompt are all required")
	}
	if cfg.Seeds < 1 {
		return score.Results{}, fmt.Errorf("eval: --seeds must be >= 1")
	}
	if cfg.MaxPatch < 1 {
		return score.Results{}, fmt.Errorf("eval: --max-patch must be >= 1")
	}
	packets, err := LoadPackets(cfg.PacketsPath)
	if err != nil {
		return score.Results{}, err
	}
	scaffoldRaw, err := os.ReadFile(cfg.PromptPath)
	if err != nil {
		return score.Results{}, fmt.Errorf("eval: read prompt: %w", err)
	}
	scaffold := string(scaffoldRaw)
	timeout := cfg.HTTPTimeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	client := &http.Client{Timeout: timeout}

	seeds := make([]int, cfg.Seeds)
	for i := range seeds {
		seeds[i] = i
	}
	var verdicts []score.Verdict
	hist := map[string]int{}
	seedHists := make([]map[string]int, cfg.Seeds)
	perSeed := make([][]score.Verdict, cfg.Seeds)
	for si := range seeds {
		seedHists[si] = map[string]int{}
		for _, p := range packets {
			v := seedVerdict(client, cfg, scaffold, p, seeds[si], seedHists[si])
			verdicts = append(verdicts, v)
			perSeed[si] = append(perSeed[si], v)
		}
		for k, n := range seedHists[si] {
			hist[k] += n
		}
	}
	gold := map[string]string{}
	for _, p := range packets {
		gold[p.Accession] = p.Label
	}
	// Per-seed histograms are tallied live during each seed's loop so
	// patch-intermediate gate failures are attributed to their seed.
	perSeedAcct := make([]score.SeedAccounting, cfg.Seeds)
	for si, vs := range perSeed {
		ac := score.SeedAccounting{Seed: seeds[si], GoldSignalsHit: []string{}, FactGateHistogram: map[string]int{}}
		labeled, match := 0, 0
		for _, v := range vs {
			if v.Verdict == "ABSTAIN" {
				ac.Abstained++
			} else {
				ac.Decided++
			}
			g := gold[v.Accession]
			if g == "" || v.Verdict == "ABSTAIN" {
				continue
			}
			labeled++
			if v.Verdict == g {
				match++
				if g == "SIGNAL" {
					ac.GoldSignalsHit = append(ac.GoldSignalsHit, v.Accession)
				}
			} else {
				ac.WrongDeliveries++
			}
		}
		if len(vs) > 0 {
			ac.AbstainRate = float64(ac.Abstained) / float64(len(vs))
		}
		ac.AgreementOnDecided = 1
		if labeled > 0 {
			ac.AgreementOnDecided = float64(match) / float64(labeled)
		}
		sort.Strings(ac.GoldSignalsHit)
		perSeedAcct[si] = ac
	}
	for si := range perSeed {
		for k, n := range seedHists[si] {
			perSeedAcct[si].FactGateHistogram[k] = n
		}
	}
	pooled := score.SeedAccounting{GoldSignalsHit: []string{}, FactGateHistogram: map[string]int{}}
	labeled, match := 0, 0
	for _, v := range verdicts {
		if v.Verdict == "ABSTAIN" {
			pooled.Abstained++
		} else {
			pooled.Decided++
		}
		g := gold[v.Accession]
		if g == "" || v.Verdict == "ABSTAIN" {
			continue
		}
		labeled++
		if v.Verdict == g {
			match++
		} else {
			pooled.WrongDeliveries++
		}
	}
	pooledRate := 0.0
	if len(verdicts) > 0 {
		pooledRate = float64(pooled.Abstained) / float64(len(verdicts))
	}
	pooledAgree := 1.0
	if labeled > 0 {
		pooledAgree = float64(match) / float64(labeled)
	}
	// Pooled gold SIGNALs by accession: majority vote across seeds
	// (ties break toward ABSTAIN), then hits where the majority
	// delivers SIGNAL on a gold SIGNAL packet.
	votes := map[string]map[string]int{}
	for _, v := range verdicts {
		if votes[v.Accession] == nil {
			votes[v.Accession] = map[string]int{}
		}
		votes[v.Accession][v.Verdict]++
	}
	var pooledHits []string
	for acc, tally := range votes {
		best, bestN := "ABSTAIN", -1
		for _, cand := range []string{"SIGNAL", "NO SIGNAL", "ABSTAIN"} {
			if tally[cand] > bestN {
				best, bestN = cand, tally[cand]
			}
		}
		if best == "SIGNAL" && gold[acc] == "SIGNAL" {
			pooledHits = append(pooledHits, acc)
		}
	}
	sort.Strings(pooledHits)
	for k, n := range hist {
		pooled.FactGateHistogram[k] = n
	}
	res := score.Results{
		Packets: len(packets),
		Decoding: score.DecodingParams{
			Temperature: cfg.Temperature,
			TopP:        cfg.TopP,
			MaxTokens:   cfg.MaxTokens,
			Seeds:       seeds,
		},
		PerSeed:           perSeedAcct,
		PooledDecided:     pooled.Decided,
		PooledAbstained:   pooled.Abstained,
		PooledAbstainRate: pooledRate,
		PooledAgreement:   pooledAgree,
		PooledWrong:       pooled.WrongDeliveries,
		GoldSignalsHit:    pooledHits,
		FactGateHistogram: pooled.FactGateHistogram,
	}
	if err := os.MkdirAll(cfg.OutDir, 0755); err != nil {
		return score.Results{}, fmt.Errorf("eval: mkdir out: %w", err)
	}
	blob, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return score.Results{}, err
	}
	blob = append(blob, '\n')
	if err := os.WriteFile(filepath.Join(cfg.OutDir, "results.json"), blob, 0644); err != nil {
		return score.Results{}, fmt.Errorf("eval: write results.json: %w", err)
	}
	var jl bytes.Buffer
	for _, v := range verdicts {
		b, err := json.Marshal(v)
		if err != nil {
			return score.Results{}, err
		}
		jl.Write(b)
		jl.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(cfg.OutDir, "verdicts.jsonl"), jl.Bytes(), 0644); err != nil {
		return score.Results{}, fmt.Errorf("eval: write verdicts.jsonl: %w", err)
	}
	return res, nil
}
