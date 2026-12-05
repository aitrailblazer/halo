# Submission

## Track

- Track: ft-gemma
- Model: google/gemma-4-26B-A4B-it
- Best-use tracks: none
- Team lead: @aitrailblazer
- Branch of the public fork that holds the final code: work

## What changed and why

The base model already reads a Form 4 filing well; what it lacks is a decision rule it can be trusted with. We post-trained it with Halo SFT on packets labeled by a deterministic oracle: a parser that extracts the filing's facts and applies pre-registered thresholds (a discretionary trade at 10 percent of holdings or more is a SIGNAL, at 2 percent or less is NO SIGNAL, a plan trade is NO SIGNAL, and anything the packet cannot ground, including a missing holdings base, is an ABSTAIN). The model answers in a compact JSON verdict whose stated facts are checked by the same oracle at eval time, so a verdict that invents its numbers does not count as delivered. The final dataset (v3.1) adds a 1,100-row boundary patch aimed at the two failures measured on the previous run: abstaining on a trade sitting exactly at the 10 percent line, and deciding on a packet whose size cannot be grounded.

## Result

Headline: wrong deliveries on the locked 102-packet eval, base model 3, post-trained 0. Measured on 1x H200, bf16, greedy decoding (temperature 0), production scaffold, 3 seeds pooled, both sides in the same job.

- Decided of 102: base 95, post-trained 88
- Abstained of 102: base 7, post-trained 14
- Agreement on decided: base 0.968, post-trained 1.000
- Wrong deliveries: base 3, post-trained 0
- Gold SIGNALs delivered of 3: base 2, post-trained 2 (the third is a J-code filing whose substance is in its footnotes; it abstains by design)

## How to reproduce

```bash
bash decider/run_all.sh
```

The full run (train, then score) takes about 110 minutes on H200: training on 2 GPUs about 42 minutes (seed 1234), then scoring the trained checkpoint on 1 GPU, 3 seeds, about 60 minutes.

## What it builds on

Nothing of anyone else's. The filing corpus, the oracle, the packet format, and the locked eval are the author's own prior work (the Decider screening system), declared here and described in the writeup.

## Limits

Form 4 only; other forms need their own oracle and gold labels. The eval is 102 packets, so the agreement figure carries a wide interval. Training variance across seeds is real: a second draw on near-identical data (run 4, disclosed in the writeup) abstained on both decidable SIGNALs and delivered one wrong verdict. The J-code class abstains by design. Nothing here is investment advice; the verdicts screen filings for human review.

## Acknowledgment

- Rules read and accepted by: <!-- @aitrailblazer, YYYY-MM-DD: Constantine fills/confirms this line himself at packaging -->

Declaration (per the official How to Submit guide, section 7):

- I declare that this is my team's original work, and that we have followed the rules of the competition.
- We have not used any data or models that we are not allowed to use.
- We have not tried to trick the judges or the evaluation in any way.
- We have credited everyone whose work we used.
