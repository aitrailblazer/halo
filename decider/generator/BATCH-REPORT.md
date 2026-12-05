# Full batch report: synthetic Form 4 v2 (10,000 packets)

- Date (UTC): 2026-12-02T05:46:17.317518Z
- Master seed: 20261202
- Out dir: batch-full
- Attempts: 10000, accepted: 10000

## Discards by cause

None: 0 discards (every rendered packet passed the round-trip filter on first attempt).

## Verdict mix (target ~35%% SIGNAL / 45%% NO SIGNAL / 20%% ABSTAIN)

| verdict | count | pct |
|---|---|---|
| SIGNAL | 3500 | 35.0% |
| NO SIGNAL | 4500 | 45.0% |
| ABSTAIN | 2000 | 20.0% |

## Row-count histogram (transaction rows per packet)

| rows | count |
|---|---|---|
| 1 | 574 |
| 2-4 | 1561 |
| 5-9 | 2473 |
| 10-14 | 2392 |
| 15-20 | 701 |
| 21-30 | 1189 |
| 31-40 | 1110 |

## Knob coverage (packets carrying each knob)

| knob | count |
|---|---|---|
| A_grant | 7106 |
| ESPP | 750 |
| F_withholding | 6537 |
| G_gift | 5053 |
| J_only | 750 |
| M_netting | 900 |
| P_cluster | 2217 |
| S_cluster | 3182 |
| boundary | 500 |
| derivative | 5098 |
| holdings_row | 2858 |
| large_table | 3000 |
| plan_10b5-1 | 1250 |
| small_pct | 1632 |

## Scenarios x verdicts

| scenario | n | SIGNAL | NO SIGNAL | ABSTAIN |
|---|---|---|---|---|
| B_10_HIGH_S | 50 | 50 | 0 | 0 |
| B_10_LOW_S | 50 | 0 | 0 | 50 |
| B_2_HIGH_P | 50 | 0 | 0 | 50 |
| B_2_HIGH_S | 50 | 0 | 0 | 50 |
| B_2_LOW_CLUST_S | 50 | 0 | 50 | 0 |
| B_2_LOW_P | 50 | 0 | 50 | 0 |
| B_2_LOW_S | 50 | 0 | 50 | 0 |
| B_5_HIGH_S | 50 | 50 | 0 | 0 |
| B_5_LOW_P | 50 | 0 | 0 | 50 |
| B_5_LOW_S | 50 | 0 | 0 | 50 |
| ESPP | 750 | 0 | 750 | 0 |
| J_ONLY | 750 | 0 | 0 | 750 |
| MECHANICS | 1250 | 0 | 1250 | 0 |
| ON_LINE | 1000 | 0 | 0 | 1000 |
| PLAN_10B51 | 1250 | 0 | 1250 | 0 |
| SIGNAL_CLUSTER_5_10 | 900 | 900 | 0 | 0 |
| SIGNAL_P_CLUSTER | 750 | 750 | 0 | 0 |
| SIGNAL_SINGLE | 750 | 750 | 0 | 0 |
| SIGNAL_S_CLUSTER | 1000 | 1000 | 0 | 0 |
| SMALL | 1100 | 0 | 1100 | 0 |

## Collision check

- Real sample names checked: 16
- Fictional issuer/insider/ticker collisions: 0
- Accession collisions/dups: 0
- Result: PASS (fictional names and accessions only).

## Repro

    python3 f4_batch.py --out batch-full --seed 20261202 --n 10000

Files: packets/*.md, ground-truth.jsonl, BATCH-REPORT.md.
Commit note: only ground-truth.jsonl, BATCH-REPORT.md, and the generator code are committed to the coordination repo under halo/generator-v2-full/; the 10,000 packet files are NOT committed. They are reproducible byte-for-byte from the committed code alone via the command above.
Whitespace note: body tokens are joined with blank lines; the oracle strips tokens, so padding spaces from XML flattening are normalized away.
