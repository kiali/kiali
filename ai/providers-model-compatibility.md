# Provider and model compatibility

`ai.chat.providers[].models[].reasoning_effort` is optional. When it is empty, Kiali defaults it to `medium` if that value is accepted for the provider and model; otherwise the parameter is omitted (non-reasoning models, or models that support effort but not `medium`). When it is set, Kiali checks the value against the provider and the model id, then sends it through that provider's native client.

The check lives in `config/ai/ai_compatibility.go`. This page is the source for those rules. Model families accept different subsets, and a value that is valid for the provider can still be rejected for one model.

## Contents

- [OpenAI](#openai)
  - [What Kiali sends](#openai-what-kiali-sends)
  - [Reasoning effort values](#openai-reasoning-effort-values)
  - [Model support](#openai-model-support)
- [Anthropic](#anthropic)
  - [What Kiali sends](#anthropic-what-kiali-sends)
  - [Effort values](#anthropic-effort-values)
  - [Model support](#anthropic-model-support)
- [Google](#google)
  - [What Kiali sends](#google-what-kiali-sends)
  - [Thinking level values](#google-thinking-level-values)
  - [Model support](#google-model-support)
  - [Gemini 2.5 thinking budget](#gemini-25-thinking-budget)
- [Lightspeed](#lightspeed)

## OpenAI

Source: [Reasoning models](https://developers.openai.com/api/docs/guides/reasoning?api-mode=responses).

### What Kiali sends

For `type: openai`, Kiali always attaches function tools in chat.

- For `gpt-6*` models, Kiali uses the OpenAI Responses API (`/v1/responses`) and sets `reasoning.effort` from config (default `medium`). Tool results are returned with `previous_response_id` and `function_call_output` items.
- For other OpenAI models, Kiali uses Chat Completions and sets `reasoning_effort`. Models that accept `none` get `reasoning_effort=none` when tools are attached; otherwise the configured effort is sent.

On tool-free calls (for example conversation reduction), Kiali still uses Chat Completions with the configured effort.

### Reasoning effort values

Supported values are model-dependent and can include `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, and `max`. Lower effort favors speed and fewer tokens. Higher effort makes the model think more completely. Models also reason adaptively: simpler tasks use fewer tokens than complex ones at the same setting.

| Effort | Best for |
| --- | --- |
| `none` | Latency-critical tasks that do not benefit from reasoning or multi-chained tool calls. For latency-sensitive `gpt-5.5` use cases, start with `low` and move to `none` only if required. Common cases: voice, fast information retrieval, and classification. |
| `low` | Efficient reasoning with a modest latency increase. Tool use, planning, search, or multi-step decisions where speed and cost still matter. Common cases: data analysis, drafting, execution-oriented coding, and customer support. |
| `medium` | Quality and reliability matter, and the task needs planning, complex reasoning, or judgement. Default for most workloads. Common cases: agentic coding, research, spreadsheets and slides, and long-horizon work. |
| `high` | Hard reasoning, complex debugging, deep planning, and high-value tasks where quality matters more than latency. Compare `medium` and `high` on the actual task. |
| `xhigh` | Deep research, asynchronous workflows, and long agentic runs. Use it when evals show a benefit that justifies the extra latency and cost. Common cases: security and code review, enterprise productivity, and hard coding workflows. |
| `max` | Maximum reasoning for the most complex tasks. If you already use `xhigh`, compare `max` before adopting it. |

`minimal` is one of the supported values in the same guide, but it is not a row in that table. Some models accept it and some reject it. See the model notes below.

Defaults are also model-dependent. `gpt-5.5` and GPT-5.6 default to `medium`. GPT-6.1 Sol, GPT-6 Sol, and GPT-6 Luna also default to `medium`. Omitting `reasoning_effort` keeps that default.

### Model support

Kiali enforces these subsets. A model id that matches none of the specific patterns uses the provider fallback (`none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`), which is what an Azure deployment name needs. The API can still reject a value for a model that is not listed here.

| Model id | Accepted `reasoning_effort` |
| --- | --- |
| `gpt-3.5*`, `gpt-4*`, `davinci-*`, `babbage-*`, `chat-latest`, `gpt-5-search-api*` | Not supported. These models reject the parameter. |
| `gpt-5-pro*` | `high` |
| `gpt-5.1*` | `none`, `low`, `medium`, `high` |
| `gpt-5`, `gpt-5-mini*`, `gpt-5-nano*` | `low`, `medium`, `high`. Models before `gpt-5.1` do not accept `none`. |
| `gpt-5.*` (`gpt-5.2` and later, including `gpt-5.6-luna`) | `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max` |
| `o1-pro*`, `o3-pro*` | `high` |
| `o1*`, `o3*`, `o4*` | `low`, `medium`, `high` |
| `gpt-6.3-astra*` | `low`, `medium`, `high`, `xhigh`, `max`. `none` and `minimal` return HTTP 400. |
| `gpt-6.1*` (GPT-6.1 Sol) | `low`, `medium`, `high`, `xhigh`, `max`. Does not accept `none` or `minimal`. Defaults to `medium`. |
| `gpt-6.2*` (GPT-6.2 Astra and GPT-6.2 Sol) | `minimal`, `low`, `medium`, `high`, `xhigh`, `max`. `none` returns HTTP 400. Chat uses Responses. |
| `gpt-6`, `gpt-6-astra*` (GPT-6 Astra) | `minimal`, `low`, `medium`, `high`, `xhigh`, `max`. `none` returns HTTP 400. |
| `gpt-6*` otherwise (including `gpt-6-luna`) | `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`. GPT-6 Luna defaults to `medium`. |

`reasoning.mode` (`standard` or `pro`) is a separate Responses API control. Kiali does not set it. Pro mode does more work and costs more; it does not replace `reasoning_effort`.

## Anthropic

Source: [Effort](https://platform.claude.com/docs/en/build-with-claude/effort).

### What Kiali sends

For `type: anthropic`, Kiali calls the Messages API and sets `output_config.effort`. It does not send `reasoning_effort`. Anthropic's OpenAI-compatible endpoint ignores that field; Kiali does not rely on a wrapper to translate it.

With no value, the model's default applies. Most Claude models default to `high`. Claude Opus 5.5 and Claude Haiku 5.5 default to `medium`. Setting the default explicitly is the same as omitting it.

Effort controls how many tokens Claude spends on the whole response, including text, tool calls, and thinking. Lower effort means fewer and shorter tool calls. It is a behavioral signal, not a hard token budget.

### Effort values

| Level | Description | Typical use |
| --- | --- | --- |
| `max` | Highest capability, with no constraint on token spending. | Deepest reasoning and the most thorough analysis. |
| `xhigh` | Extended capability for long-horizon work. | Agentic and coding tasks that run a long time. |
| `high` | As many tokens as the task needs. Default on every effort-capable model except Claude Opus 5.5 and Claude Haiku 5.5. | Complex reasoning, difficult coding, agentic tasks. |
| `medium` | Balanced token savings. Default on Claude Opus 5.5 and Claude Haiku 5.5. | Agentic work that needs a balance of speed, cost, and quality. |
| `low` | Most efficient, with some loss of capability. | Simpler, latency-sensitive, or high-volume tasks. |

Not every model that supports `max` supports `xhigh`. `adaptive` is a thinking mode, not an effort level, and Kiali does not accept it here.

### Model support

On the Claude API, effort is available for:

- Claude Fable 5.2, Fable 5.1, and Fable 5
- Claude Mythos 5.2, Mythos 5.1, Mythos 5, and Mythos Preview
- Claude Opus 5.5, Opus 5, Opus 4.8, Opus 4.7, Opus 4.6, and Opus 4.5
- Claude Sonnet 5.5, Sonnet 5, and Sonnet 4.6
- Claude Haiku 5.5

`max` is available on Claude Fable 5.2, Mythos 5.2, Fable 5.1, Mythos 5.1, Fable 5, Mythos 5, Mythos Preview, Opus 5.5, Opus 5, Opus 4.8, Opus 4.7, Opus 4.6, Sonnet 5.5, Sonnet 5, Sonnet 4.6, and Haiku 5.5.

`xhigh` is available on Claude Fable 5.2, Mythos 5.2, Fable 5.1, Mythos 5.1, Fable 5, Mythos 5, Opus 5.5, Opus 5, Opus 4.8, Opus 4.7, Sonnet 5.5, Sonnet 5, and Haiku 5.5. Mythos Preview, Opus 4.6, and Sonnet 4.6 support `max` and do not support `xhigh`.

Kiali maps that onto model ids as follows. A Claude id that matches none of the tighter rows uses `low`, `medium`, `high`, `xhigh`, and `max`.

| Model id | Accepted `reasoning_effort` |
| --- | --- |
| `claude-3*`, `claude-haiku-4*`, `claude-sonnet-4-5*`, `claude-sonnet-4-0*`, `claude-sonnet-4-20250514`, `claude-opus-4-1*`, `claude-opus-4-0*`, `claude-opus-4-20250514` | Not supported. |
| `claude-opus-4-5*` | `low`, `medium`, `high` |
| `claude-opus-4-6*`, `claude-sonnet-4-6*`, `claude-mythos-preview*` | `low`, `medium`, `high`, `max` |
| Other `claude-*` ids (Fable, Mythos 5 and later, Opus 5 and 4.7/4.8, Sonnet 5, Haiku 5.5) | `low`, `medium`, `high`, `xhigh`, `max` |

## Google

Source: [Thinking](https://docs.cloud.google.com/gemini/platform/models/capabilities/thinking).

### What Kiali sends

For `type: google`, Kiali sets `thinkingConfig.thinkingLevel` inside `GenerateContentConfig`. There is no `reasoning_effort` field in `google.golang.org/genai`. The config value stays lowercase (`minimal`, `low`, `medium`, `high`, `xhigh`); Kiali sends the API's uppercase level (`MINIMAL`, `LOW`, `MEDIUM`, `HIGH`, `XHIGH`).

Do not send `thinking_level` and `thinking_budget` in the same request. Kiali only sends `thinkingLevel`.

`MINIMAL` is not supported on Gemini 4. `XHIGH` is supported on Gemini 4 Neon, Gemini 4 Neon for cyber, and Gemini 4 Hydrogen.

### Thinking level values

| Level | Behavior |
| --- | --- |
| `MINIMAL` | Fewest thinking tokens. Straightforward tasks that do not need extended reasoning. Not supported on Gemini 4. Multi-turn requests at this level require thought signatures. |
| `LOW` | Fewer thinking tokens and faster responses. High-throughput, low-complexity work. |
| `MEDIUM` | Balances quality and latency. Moderate tasks that benefit from intermediate reasoning. |
| `HIGH` | Large thinking budget for deep reasoning, multi-step problems, formal code verification, or multi-turn tool use. |
| `XHIGH` | Maximum thinking capacity for the hardest math, science, formal verification, and long-horizon software tasks. Gemini 4 Neon, Gemini 4 Neon for cyber, and Gemini 4 Hydrogen. |

### Model support

Gemini 3 and later use `thinking_level`. The levels and defaults below are from the Gemini thinking guide. Kiali checks the subsets that differ from `minimal` / `low` / `medium` / `high`. Other `gemini-*` ids, including Gemini 3 Flash and Gemini 3.5/3.6 Flash, accept those four levels. An unknown model id on a Google provider may also use `xhigh`.

| Model | Supported levels | Default |
| --- | --- | --- |
| Gemini 4 Neon, Gemini 4 Neon for cyber, Gemini 4 Hydrogen | `LOW`, `MEDIUM`, `HIGH`, `XHIGH` | `HIGH` |
| Gemini 4 Carbon for cyber, Gemini 4 Argon Cyber Permissive | `LOW`, `MEDIUM`, `HIGH` | `HIGH` |
| Gemini 4 Carbon, Gemini 4 Argon | `LOW`, `MEDIUM`, `HIGH` | `MEDIUM` |
| Gemini 3.8 Flash, Gemini 3.8 Flash Cyber, Gemini 3.7 Flash | `LOW`, `MEDIUM`, `HIGH` | `MEDIUM` |
| Gemini 3.6 Flash | `MINIMAL`, `LOW`, `MEDIUM`, `HIGH` | `MEDIUM` |
| Gemini 3.5 Flash | `MINIMAL`, `LOW`, `MEDIUM`, `HIGH` | `MEDIUM` |
| Gemini 3.5 Flash-Lite, Gemini 3.1 Flash-Lite | `MINIMAL`, `LOW`, `MEDIUM`, `HIGH` | `MINIMAL` |
| Gemini 3.1 Pro preview | `LOW`, `MEDIUM`, `HIGH` | `HIGH` |
| Gemini 3 Flash preview | `MINIMAL`, `LOW`, `MEDIUM`, `HIGH` | `HIGH` |
| Gemini 3.1 Flash Image, Gemini 3.1 Flash-Lite Image | `MINIMAL`, `HIGH` | `MINIMAL` |
| Gemini 3 Pro Image | `HIGH` | `HIGH` |
| Gemini Robotics ER 2, Gemini Robotics ER 2 Streaming | `MINIMAL`, `LOW`, `MEDIUM`, `HIGH` | `HIGH` |

Kiali's tighter model-id rules:

| Model id | Accepted `reasoning_effort` |
| --- | --- |
| `gemini-2.5*`, `gemini-embedding*` | Not supported. |
| `gemini-3-pro-image*` | `high` |
| `gemini-3.1-flash-image*`, `gemini-3.1-flash-lite-image*` | `minimal`, `high` |
| `gemini-3.1-pro*` | `low`, `medium`, `high` |
| `gemini-4-neon*`, `gemini-4-hydrogen*` | `low`, `medium`, `high`, `xhigh` |
| `gemini-4*` otherwise | `low`, `medium`, `high` |
| Other `gemini-*` | `minimal`, `low`, `medium`, `high` |

### Gemini 2.5 thinking budget

Do not send `thinking_level` to Gemini 2.5 or earlier. The request returns an error. Those models use `thinking_budget`, a soft token limit. Kiali's `reasoning_effort` setting does not map to that integer, so `gemini-2.5*` rejects it.

If the budget is omitted, Gemini 2.5 chooses one dynamically, up to 8,192 tokens. `thinking_budget: -1` asks for that dynamic budget explicitly. `0` turns thinking off for Gemini 2.5 Flash and Flash-Lite. Gemini 2.5 Pro cannot turn thinking off.

| Model | Minimum budget | Maximum budget | Default |
| --- | --- | --- | --- |
| Gemini 2.5 Flash | 1 | 24,576 | Auto, up to 8,192 |
| Gemini 2.5 Pro | 128 | 32,768 | Auto, up to 8,192 |
| Gemini 2.5 Flash-Lite | 512 | 24,576 | Auto, up to 8,192 |

`max_output_tokens` caps thinking tokens and the final answer together. Lower `thinking_level` or `thinking_budget` to reduce cost. Lowering `max_output_tokens` can stop the response while the model is still thinking.

## Lightspeed

Lightspeed has no reasoning-effort parameter. Setting `reasoning_effort` on a Lightspeed model fails configuration validation.
