# Baseline before-read: untrained Gemma 4 26B A4B (2026-12-02)

The before-read for the ft-gemma Decider entry: the base model, unmodified,
scored on the locked 102-packet insider Form 4 eval set with the production
Arm F scaffold, the deterministic oracle fact gate, and the recount patch
loop (max 5 generations). One seed (spike scope; the full Phase 4 form is
3 seeds).

## Run

- HF Job 6b10678a2568543f63dd8bb1, flavor h200 (1x Nvidia H200, 141 GB),
  $0.0833/min. Running time 341 s, job cost about $0.47.
- Image vllm/vllm-openai:latest; vLLM serving google/gemma-4-26B-A4B-it,
  bf16, max model len 16384, on localhost; decider-eval (Go, coordination
  commit b5e0538 tree) against http://localhost:8000/v1/chat/completions.
- Decoding: temperature 0, top_p 1, max_tokens 1024, seed 0.
- A first attempt (job 6b106690219d723235d4a023) was cancelled by us after
  about 16 minutes (about $1.30) when its eval calls 404ed: the script had
  passed the endpoint as /v1 instead of the full /v1/chat/completions URL
  the tool posts to. No scored output from that attempt is used anywhere.

## Results (results.json in this directory)

- Decided 95 of 102; abstained 7; abstain rate 0.069.
- Agreement on decided: 0.968 (92 of 95).
- **Wrong deliveries: 3.** The entry's hard constraint is zero; the
  untrained model fails it. Its stated facts pass the gate, but its verdict
  logic errs on 3 decided packets.
- Gold SIGNALs delivered: 2 of 3 (0001104659-26-112496, the J-code packet,
  and 0001199039-26-000016). Missed: 0001251445-26-000004.
- Fact-gate failure histogram over patch generations: codes 52,
  disc_shares 46, clustered 5, unparseable 1.

## Reading

Against the local 9B Arm F record (decided 74/101 decided-gold, abstain
0.27, 0 of 3 SIGNALs in v1; 1 of 3 in the recount revision; zero wrong
deliveries in both), the untrained 26B is bolder and broader: it decides
almost everything and already finds 2 of the 3 SIGNALs, but it breaks the
one rule the entry cannot break, delivering 3 wrong verdicts. The SFT
program's job is therefore precise: keep the coverage, teach the verdict
discipline and the abstain band, and drive wrong deliveries to zero.
Success stays pre-registered: 2 of 3 gold SIGNALs delivered with zero
wrong deliveries, agreement floor 0.98, abstain ceiling 0.40.

## Artifact note

verdicts.jsonl was printed base64 into the job log and truncated by the
log pipeline at 16 KB per line; results.json (complete above) is the
record of this run. Future jobs chunk base64 output at 12 KB.
