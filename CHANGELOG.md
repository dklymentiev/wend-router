# Changelog

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and versions follow [Semantic Versioning](https://semver.org/).

## [0.2.2] - 2026-12-22

### Fixed

- One caller's bad request no longer takes a model away from everybody else.
  - A malformed tool call, or any 400 that merely mentioned tools, marked the
    model as having no tools for good. A refused parameter ("Thinking level is
    not supported for this model") put the model aside for an hour. Such errors
    now go back to the caller and leave the model alone; only a refusal that
    says the model lacks tools or vision, or is not served, marks it.
  - A model that answered within the last day is not taken for gone on a single
    404. Three in a row pause it for 30 seconds, longer if they go on.
  - A refused image on a request that also had tools switched off tools instead
    of vision.
  - A "maximum context length" refusal could shrink the model's context to the
    size of one request. The router now takes the limit the refusal states.
  - A prompt refused by moderation with a 403 put the model aside for an hour.
- Marks saved by an earlier version stay in `router-state.json`. To clear them,
  remove the provider and add it again.

## [0.2.1] - 2026-11-23

### Fixed

- Filter: a non-streamed answer now gets the original values back even when its
  JSON writes `<` and `>` as `\u003c` and `\u003e`. The router writes them that
  way itself when it assembles a streamed upstream answer into one response, so
  such answers came back with the placeholders (`<HOST_1>`, `<PERSON_1>`) left in.
  Streamed answers were not affected.

## [0.2.0] - 2026-11-09

The first public release.

### Added

- One local endpoint for many LLM providers: OpenAI Chat Completions
  (`/v1/chat/completions`, `/v1/models`) and the Anthropic Messages API
  (`/v1/messages`, streaming and tool use).
- Fifteen providers known out of the box, three of them usable without a key;
  any OpenAI-compatible server can be added as your own.
- Automatic failover: a model that errors, is out of quota or stays silent is
  replaced by the next one before the caller sees anything; a model that
  stalls midway is cut off.
- Quota awareness from `Retry-After` and rate-limit headers, and learned
  pauses when a provider does not send them.
- Background checks of idle models and a test battery (tool calls, vision,
  JSON, instructions, reasoning, code) that records what each model can do.
  Both can be started and stopped from the dashboard.
- Profiles by capability, speed, context, price and training policy, with
  pinned and last-resort models; six built in.
- Hedged requests: a profile can ask a second model when the first is slow to
  start.
- Paid models only within a per-request cost cap and a daily budget.
- Filter: listed terms are replaced with placeholders before a request leaves
  and restored in the answer, streamed answers included; a test panel shows
  the round trip on a chosen model.
- Filter kinds: any email, card number, IBAN, SSN, phone, API key, password,
  IP, URL, and account, passport or birth-date numbers after their keyword,
  from an editable catalogue (`entities.json`) to which you can add your own.
- Dashboard: Simple (`/dashboard`) and Pro (`/pro`), with the Pipe, a live
  view of every request; the latest traffic is kept in memory.
- Usage per day, model and client; optional traffic recording to disk.
- A request is served only by what it asked for: a profile by its models,
  `provider/model` by exactly that model, a bare model name by that model at
  any provider; otherwise a quick error, and 404 for an unknown name.
- Help on every dashboard page, with a copy for an agent; the same guides as
  Markdown at `/help`.
- Installers for Linux, macOS (`install.sh`) and Windows (`install.ps1`): build
  from source with Go or in Docker, or fetch Go just for the build, or take
  the ready binary checked against `SHA256SUMS`.
- Release binaries for Linux, macOS and Windows on amd64 and arm64; examples
  for curl, Python, Node and coding agents.

[0.2.2]: https://github.com/dklymentiev/wend-router/releases/tag/v0.2.2
[0.2.1]: https://github.com/dklymentiev/wend-router/releases/tag/v0.2.1
[0.2.0]: https://github.com/dklymentiev/wend-router/releases/tag/v0.2.0
