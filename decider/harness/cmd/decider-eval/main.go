// Command decider-eval is the eval_command engine (SPEC 3.1): per
// packet per seed it POSTs one generation to an OpenAI-compatible chat
// endpoint, gates the JSON claim through the fact oracle, and runs the
// recount patch loop on fact failure. Exit 0 means the run completed;
// metric failures are data, not exit failures.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"halo-go-tooling/internal/eval"
)

func main() {
	packets := flag.String("packets", "", "JSONL packet file (default: the locked 102)")
	endpoint := flag.String("endpoint", "", "OpenAI-compatible chat completions endpoint of a served model")
	model := flag.String("model", "decider", "model name sent in the chat completions body")
	seeds := flag.Int("seeds", 3, "number of seeds per packet")
	out := flag.String("out", "", "output directory for results.json + verdicts.jsonl")
	oracle := flag.String("oracle", "", "path to form4_oracle.py")
	prompt := flag.String("prompt", "prompts/armf-production.txt", "Arm F scaffold prompt file (versioned in the repo; default is the production scaffold)")
	maxPatch := flag.Int("max-patch", 5, "total generations per seed including patches (SPEC 3.1: max 5)")
	temperature := flag.Float64("temperature", 0.0, "decoding temperature (recorded in results.json)")
	topP := flag.Float64("top-p", 1.0, "decoding top-p (recorded in results.json)")
	maxTokens := flag.Int("max-tokens", 1024, "max completion tokens (recorded in results.json)")
	flag.Parse()

	res, err := eval.Run(eval.Config{
		PacketsPath: *packets,
		Endpoint:    *endpoint,
		Model:       *model,
		Seeds:       *seeds,
		OutDir:      *out,
		OraclePath:  *oracle,
		PromptPath:  *prompt,
		MaxPatch:    *maxPatch,
		Temperature: *temperature,
		TopP:        *topP,
		MaxTokens:   *maxTokens,
		HTTPTimeout: 120 * time.Second,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "decider-eval: ERROR %v\n", err)
		flag.Usage()
		os.Exit(2)
	}
	fmt.Printf("decider-eval: complete packets=%d pooled_decided=%d pooled_abstained=%d abstain_rate=%.3f agreement=%.3f wrong=%d gold_signals_hit=%v out=%s\n",
		res.Packets, res.PooledDecided, res.PooledAbstained,
		res.PooledAbstainRate, res.PooledAgreement, res.PooledWrong,
		res.GoldSignalsHit, *out)
}
