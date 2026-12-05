#!/usr/bin/env bash
# Score a checkpoint on the locked Form 4 eval (decider-eval-102).
# Usage: bash decider/run_eval.sh <checkpoint_dir_or_hf_repo> [seeds]
# Runs on the Halo image: serves the checkpoint locally (bf16, greedy),
# then runs decider-eval with the production scaffold and the oracle fact gate.
set -euo pipefail

CKPT="${1:?usage: run_eval.sh <checkpoint_dir_or_hf_repo> [seeds]}"
SEEDS="${2:-3}"
HERE="$(cd "$(dirname "$0")" && pwd)"
WORK="$(mktemp -d)"
trap 'kill ${SERVER_PID:-} 2>/dev/null || true' EXIT

# Eval data: committed copy if present, else the public HF dataset.
EVAL_JSONL="$HERE/eval-102.jsonl"
if [ ! -f "$EVAL_JSONL" ]; then
  EVAL_JSONL="$WORK/eval-102.jsonl"
  curl -sL "https://huggingface.co/datasets/AITrailblazer/decider-eval-102/resolve/main/eval-102.jsonl" -o "$EVAL_JSONL"
fi

# decider-eval: committed binary if present, else build from the Go source.
EVAL_BIN="$HERE/decider-eval"
if [ ! -x "$EVAL_BIN" ]; then
  (cd "$HERE/harness" && go build -o "$WORK/decider-eval" ./cmd/decider-eval)
  EVAL_BIN="$WORK/decider-eval"
fi

# Minimal OpenAI-compatible server for the checkpoint (same pattern used in
# every measurement job of this entry: greedy decoding, chat template).
cat > "$WORK/server.py" <<'PYEOF'
import json, sys, threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import torch
from transformers import AutoTokenizer
try:
    from transformers import AutoModelForCausalLM as ModelCls
except Exception:
    from transformers import AutoModelForImageTextToText as ModelCls

path = sys.argv[1]
tok = AutoTokenizer.from_pretrained(path)
try:
    model = ModelCls.from_pretrained(path, torch_dtype=torch.bfloat16, device_map="cuda")
except Exception:
    from transformers import AutoModelForImageTextToText
    model = AutoModelForImageTextToText.from_pretrained(path, torch_dtype=torch.bfloat16, device_map="cuda")
model.eval()

class H(BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def do_GET(self):
        if self.path == "/health":
            body = b"ok"; self.send_response(200)
            self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)
    def do_POST(self):
        n = int(self.headers.get("Content-Length", 0))
        req = json.loads(self.rfile.read(n) or b"{}")
        msgs = req.get("messages", [])
        text = tok.apply_chat_template(msgs, tokenize=False, add_generation_prompt=True)
        ids = tok(text, return_tensors="pt").to("cuda")
        with torch.no_grad():
            out = model.generate(**ids, max_new_tokens=req.get("max_tokens", 1024),
                                 do_sample=False, pad_token_id=tok.pad_token_id)
        gen = out[0][ids["input_ids"].shape[1]:]
        content = tok.decode(gen, skip_special_tokens=True)
        resp = {"choices": [{"message": {"role": "assistant", "content": content}}]}
        body = json.dumps(resp).encode()
        self.send_response(200); self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)

ThreadingHTTPServer(("127.0.0.1", 8000), H).serve_forever()
PYEOF

python3 "$WORK/server.py" "$CKPT" &
SERVER_PID=$!
for i in $(seq 1 120); do
  curl -sf http://127.0.0.1:8000/health >/dev/null && break || sleep 5
done

"$EVAL_BIN" \
  --packets "$EVAL_JSONL" \
  --endpoint http://127.0.0.1:8000/v1/chat/completions \
  --model decider \
  --seeds "$SEEDS" \
  --out "$HERE/out" \
  --oracle "$HERE/form4_oracle.py" \
  --prompt "$HERE/prompts/armf-production.txt"
cat "$HERE/out/results.json"
