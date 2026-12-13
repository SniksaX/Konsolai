# Konsolai router: fine-tuned intent routing

Every request in Konsolai goes through a router first: a small model that decides whether to answer directly, inspect the system, run commands or write code. A good router means the right effort for every request, and fewer wasted model calls.

We fine-tuned that router with LoRA on Ministral-3-3B and measured it against the alternatives before trusting it.

## Intents

| Intent | What it means | Example |
| --- | --- | --- |
| answer | answer from knowledge, no inspection | "how to check how much space there is ?" |
| lookup | read-only inspection | "what is using port 8080" |
| act | change the system or run commands | "kill the process on port 8080" |
| build | create or modify code, config or docs | "rename the field and update all callers" |

## Results

| Router | Intent accuracy | Valid JSON |
| --- | --- | --- |
| Keyword rules | 58.5% | 100% |
| Base model, untuned | 68.1% | 4.3% |
| **Konsolai router** | **81.9%** | **100%** |

- **56% fewer routing errors** than keyword rules
- **+13.8 points** over the untuned base model, confirmed by a significance gate set before the results
- **100% valid structured output**, with no constrained decoding
- **Zero** change requests mistaken for plain questions

## How it was validated

The test set was frozen before training, the baselines were measured first, and the pass/fail gate was declared before anyone saw a result. It passed.

## Next

- Serve the router through llama.cpp inside Konsolai
- Extend it to memory and session decisions

## Links

- Lab code: https://github.com/SniksaX/konsolai-router
- Adapter: https://huggingface.co/Sniksax/konsolai-router-lora
