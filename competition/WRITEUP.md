# A Form 4 screener that refuses when the filing cannot support the call

Team lead: @aitrailblazer

## What we changed

We post-trained google/gemma-4-26B-A4B-it to screen SEC Form 4 insider filings. Given one filing packet, the model returns a compact JSON verdict: SIGNAL (a discretionary trade large enough to matter), NO SIGNAL (plan trades, grants, exercises, tax sales, and trades too small to matter), or ABSTAIN (the packet cannot ground a call). Two mechanisms make the verdict trustworthy. First, the training labels are written by a deterministic oracle, a parser that extracts the filing's facts and applies pre-registered thresholds: a discretionary trade at 10 percent of the insider's holdings or more is a SIGNAL, at 2 percent or less is NO SIGNAL, a plan trade is NO SIGNAL, and anything the packet cannot size, including a missing holdings base, is an ABSTAIN. Second, at evaluation the same oracle checks the facts stated inside the model's own verdict (transaction codes, discretionary share count, clustering, plan status); a verdict whose facts fail the check does not count as delivered.

## Why

The base model reads filings well and judges them badly. On our locked 102-packet eval it decided 95 packets and delivered 3 wrong verdicts, each stated with full confidence and, in the case that taught us the most, on an invented percentage: a fragmentary Marvell filing whose trade size cannot be computed from the packet was called NO SIGNAL on a basis of "0.12% of holdings", a number that appears nowhere in the filing and cannot be derived from it. A screener that invents numbers is worse than one that refuses, so we trained the refusal in as a first-class outcome and made wrong deliveries, not raw accuracy, the metric that decides success.

## How we built and measured it

Data. The oracle labels a synthetic packet generator (10,000 packets, accepted only when the oracle's parse of the generated packet round-trips to the intended facts; master seed 20261202, reproducible from the committed code). The final training set (decider-sft-v31, 11,766 rows) adds a real slice of 66 actual Form 4 filings outside the eval set, carrying human gold labels, and a 1,100-row boundary patch described below. The eval set (decider-eval-102) is 102 real filings with human gold labels (98 NO SIGNAL, 3 SIGNAL, 1 ABSTAIN), locked before training and never present in any training set.

A contamination disclosure, because it shaped this entry: our first dataset (v2) drew its 80 real rows from the eval set itself, so runs 1 and 2 were scored partly on memorized filings. We caught this while building run 3's data, rebuilt the dataset with a hard gate (zero eval accessions, verified in the build), and report only the honest runs below as results. The v2 and v3 datasets are published alongside v3.1 with cards stating this.

Training. Halo SFT, full fine-tune: expert parallel 2 on 2x H200, learning rate 1e-5 cosine, 2 epochs, effective batch 64, max length 4096, packing, completions-only loss, seed 1234. One run is about 42 minutes of training. Five draws were trained in total; the submitted checkpoint is run 5.

Evaluation. A Go harness (decider-eval) serves the model in bf16 on 1x H200, prompts with the production scaffold at temperature 0, parses the JSON verdict, and applies the oracle fact gate. Final numbers come from one job that measured the base model and run 5 side by side, 3 seeds each; all seeds returned identical verdicts (greedy decoding), so the pooled cards below are exact, not averaged luck.

## Results

Wrong deliveries on the locked 102, the headline metric: base model 3, post-trained 0.

| | decided | abstained | agreement on decided | wrong | gold SIGNALs of 3 |
|---|---|---|---|---|---|
| Base model | 95 | 7 | 0.968 | 3 | 2 |
| Run 5 (submitted) | 88 | 14 | 1.000 | 0 | 2 |

The third gold SIGNAL is a J-code filing whose substance sits in its footnotes; it abstains by design in both the base model (which delivered it, one of its correct-but-ungrounded calls) and in ours. The two decidable SIGNALs are delivered by run 5, including the filing that sits exactly on the 10.0 percent threshold.

Run history, all of it: runs 1-2, contaminated data, discarded as evidence (run 2 also delivered one wrong verdict on an unseen filing). Run 3, first honest dataset: 95 decided, 0 wrong, 2 of 3 SIGNALs; its weights were lost when HF Jobs bucket writes silently dropped most of the export (7 of 112 chunks persisted), the third such loss. Run 4, trained to fix the artifact problem with a credential-free split-upload exit (the job PUTs LFS parts to presigned URLs; completion and commit happen outside the job): weights survived and are public, but the draw regressed (90 decided, 1 wrong, 0 of 3 SIGNALs); it stands as the disclosed second draw. Diagnosis of run 4 was boundary placement in both directions, which produced the v3.1 patch: 350 oracle-labeled SIGNAL rows at 10-13 percent, 350 ABSTAIN rows at 8-10 percent, and 400 no-holdings-base ABSTAIN rows in two degraded packet shapes. One honest limit on the patch: minting degraded examples from real filings proved impossible (the non-eval real slice holds no degradable non-plan discretionary trades), so the no-base class is taught on synthetic shapes only, and the dataset card says so. Run 5, trained on v3.1, is the table above.

## How to reproduce

`bash decider/run_all.sh` from a clean checkout on the Halo image retrains from the public dataset and scores the result; `bash decider/run_eval.sh <checkpoint>` scores any checkpoint. Training needs 2x H200 and about 45 minutes; scoring 102 packets at 3 seeds takes about 60 minutes on 1x H200. All data, the oracle, the generator, and the harness are in this fork and in the linked Hugging Face repos.

## Platforms used

Halo (the competition framework) for training; Hugging Face Jobs for training and evaluation compute, and Hugging Face Hub for the model and datasets. Partner credits from Modal, Baseten, Nebius, OpenRouter, Firecrawl, Lovable, Meta, and Mistral were claimed during the competition but were not used to produce this submission, and no partner track is entered.

## Third-party materials

Gemma 4 (Google DeepMind), used under the Gemma license terms; the trained model follows that license. Filing texts are public SEC EDGAR records. The corpus, oracle, packet format, and locked eval are the author's own prior work (the Decider screening system), declared here as the rules require.

## Limits

Form 4 only; other forms need their own oracle and gold labels. The eval is 102 packets, so zero wrong deliveries is a strong result on a small set, not a guarantee at scale. Training variance across seeds is real, as the run 4 draw shows; the recipe is not yet seed-robust, and we say so rather than hide the weaker draw.
