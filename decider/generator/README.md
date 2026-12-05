# Synthetic Form 4 packet generator v2 + 10,000-packet full batch

Public-bound, fully synthetic. All issuers, insiders, accessions, and
numbers are fictional; no real filing data. The 3 sample packets from the
task package were used only as format examples and are not included here.

Layout: `f4_sampler.py` (transaction-table-first sampler with holdings
solver; v2 scales the issuer/insider pools and guarantees unique CIKs) ->
`f4_renderer.py` (exact flattened packet format) ->
`f4_batch.py` (oracle round-trip filter, batch writer, report; v2 cycles
the 200-slot scenario plan to any n and adds sampled self-check) over
`form4_oracle.py` (packaged oracle, unchanged). Full-batch outputs:
`ground-truth.jsonl` (10,000), `BATCH-REPORT.md`. The 10,000 packet files
are NOT committed; they regenerate byte-for-byte from the seed.

Regenerate: `python3 f4_batch.py --out batch-full --seed 20261202 --n 10000`
(standard library only). Self-check:
`python3 f4_batch.py --out batch-full --self-check-only --sample 500`
(expect 500/500, zero dups).
