#!/usr/bin/env bash
# Full reproduction of the submitted result: train run 5's recipe on the
# public dataset, then score the resulting checkpoint on the locked eval.
# Usage: bash decider/run_all.sh
# Hardware: training 2x H200 (~45 min), scoring 1x H200 (~60 min at 3 seeds).
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$HERE/.." && pwd)"
WORK="$(mktemp -d)"

# Training data: the public dataset repo (train.jsonl).
curl -sL "https://huggingface.co/datasets/AITrailblazer/decider-sft-v31/resolve/main/train.jsonl" -o "$WORK/train.jsonl"

# The committed recipe reads its dataset from /data/train.jsonl (the HF Jobs
# volume mount). Stage the same layout, or point a copy of the config at the
# downloaded file when /data is not writable.
CONFIG="$ROOT/halo/training/sft-run5.yaml"
if mkdir -p /data 2>/dev/null && cp "$WORK/train.jsonl" /data/train.jsonl 2>/dev/null; then
  RUN_CONFIG="$CONFIG"
else
  RUN_CONFIG="$WORK/sft-run5.yaml"
  sed "s|^dataset: .*|dataset: $WORK/train.jsonl|" "$CONFIG" > "$RUN_CONFIG"
fi

# Train: the exact launch of record for run 5 (overrides after --).
halo launch sft "$RUN_CONFIG" --nproc 2 -- \
  --save_steps=50 \
  --gradient_checkpointing=true \
  --per_device_train_batch_size=1 \
  --gradient_accumulation_steps=32 \
  --output_dir=/tmp/sft-run5

CKPT="$(ls -d /tmp/sft-run5/checkpoint-* | sort -t- -k2 -n | tail -1)"
echo "FINAL_CHECKPOINT $CKPT"

# Score the trained checkpoint (3 seeds, same job conditions as reported).
bash "$HERE/run_eval.sh" "$CKPT" 3
