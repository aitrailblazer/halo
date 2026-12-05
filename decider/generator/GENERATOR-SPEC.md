# Synthetic Form 4 Packet Generator: Spec v1 (2026-12-01)

Purpose: generate synthetic Form 4 packets in the EXACT format of the locked
corpus at decider-training-20261016/packets-179/, with programmatic ground
truth, to train the recount behavior (list every transaction row before
computing) and table identification (transaction rows vs derivative and
holdings clutter). Fictional issuers and insiders only.

## Packet format (must match the real corpus byte-style)
- Header block: ACCESSION: (fictional, format NNNNNNNNNN-YY-NNNNNN),
  FORM: 4, DOCUMENTS INCLUDED: lines with type/file/char counts,
  DOCUMENTS EXCLUDED (data/graphics/xbrl): count.
- Body: the ownership document flattened to blank-line-separated tokens,
  exactly as the real packets: reporting-owner block, then per transaction:
  security title, transaction date, coding token of the form
  "4 \n CODE \n 0" (or 1/true/false swap flag as in real packets), shares,
  price, A/D flag, shares owned after, D/I nature. Footnotes as prose tail.
- Study the 3 sample packets in the package before writing the renderer.

## Sampling
- Transaction table first (this IS the ground truth): 1 to 40 rows across
  Table I and Table II. Codes from the full Form 4 set with realistic mixes:
  discretionary P/S clusters, M exercise-and-sell pairs, F tax withholding,
  A grants, G gifts, ESPP purchases (plan flag), 10b5-1 plan sales
  (plan flag).
- Oversample large tables (15-40 rows). Include: derivative rows with
  conversion-price tokens, holdings-only rows without coding tokens,
  exercise-and-sell netting cases, J-code-only cases (correct verdict:
  ABSTAIN by design), boundary sizing with discretionary pct near the
  2% / 5% / 10% thresholds on both sides.
- Owned-after balances arithmetically consistent with the rows.

## Ground truth record (per packet, JSONL)
accession, codes (filing order), disc_shares (net of same-filing option
exercises, per the oracle's rule), clustered, plan_based, holdings base,
disc_pct, verdict = rule_verdict(parsed facts) computed AFTER the
round-trip, never the sampler's intention alone.

## Oracle round-trip filter (no packet ships unverified)
Run every rendered packet through form4_oracle.parse_packet (in package).
Parsed facts must equal the sampled ground truth exactly (codes;
disc_shares within the checker's 1% tolerance; clustered; plan flag;
amounts_complete; parse_ok). Failures are discarded and counted by cause.
Training target text: row-by-row listing "DATE | CODE | SHARES" for
transaction rows only, then the Arm F JSON object (accession, verdict,
codes, plan_based, disc_shares, clustered, basis sentence).

## Batch report
Accepted count, discard count by cause, verdict mix (target roughly
35% SIGNAL / 45% NO SIGNAL / 20% ABSTAIN-by-design), row-count histogram,
difficulty-knob coverage. Collision check: no fictional name or accession
collides with the real corpus list if provided; fictional names only.

## Pilot deliverable
200 accepted packets + ground-truth JSONL + batch report, code committed
to the coordination repo under halo/generator-v1/ with the commit hash in
the final log line.
