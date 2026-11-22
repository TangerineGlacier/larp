# CORE-125: decide/classify: Gemini Decisions API backend

Labels: `core`, `area:decide`, `sprint-17`, `must-have`, `points:3`

## Description

A classifier backend for Google's Gemini Decisions API (`gemini-decision-1`), so a hosted decision model can be the
middle level of a hook's tiers: a small local decision model first (d1 on llama-server), the hosted one for what it is
unsure of, then a chat model or nothing (D-083). Users pick any combination by naming backends in `decide.backends`
with their own URL and key; this ticket adds the one wire format larp does not speak yet.

The API is close to System One (CORE-090): the same three question types (`noul`, `choice`, `score`) with
`instructions` and `criteria`, and the same answer shapes. It differs in the request envelope, the auth header, the
bool criteria keys and the usage fields, so it is a variant of `classify.SystemOne` rather than a new client.

## Acceptance criteria

- [x] `type: "gemini"` in `decide.backends`: `url` (default `https://generativelanguage.googleapis.com/v1beta`),
      `apiKey` or `apiKeyEnv` (suggested `GEMINI_API_KEY`), `model` (default `gemini-decision-1`), optional `cost`;
      validated when settings load like the other types
- [x] Request: `POST <url>/decisions`, header `x-goog-api-key`, body `{"model", "input", "questions"}`. `input` is the
      request's state serialized as JSON in one text block (the docs ask for serialized JSON, not an object); images
      go as `{"data", "mime_type"}` blocks after it. Questions: `choice` criteria as an option-to-description map,
      `score` criteria as the ordered list, `noul` criteria as `{"true_description", "false_description"}` (from
      `contract.BoolCriteria`); question IDs checked against `[A-Za-z0-9_-]{1,64}` before sending
- [x] Reply: `answers` keyed by question ID (`choice` + `probabilities` + `confidence`; `score` + `probabilities` +
      `confidence`; `noul` + `confidence`) mapped to contract answers, marked calibrated; `usage.total_input_tokens`
      priced with `cost` (output is never billed and is always 0)
- [x] Errors classified as in `bifrostx`: 400 safety codes (`safety`, `prohibited_content`, `blocklist`,
      `image_safety`, `content_blocked`) as a non-retryable bad request that names the code; 401/403 auth; 429 rate
      limit (the free tier is 200 requests a minute and 10,000 a day); 5xx and timeouts retryable. A failure moves the
      tiered classifier to its next tier, as for every backend
- [x] Cancelled through `ctx`; no goroutine leaks; the key never appears in errors or logs
- [x] Conformance tests against an `httptest` server with request and reply fixtures in `testdata/gemini/`, built from
      the API reference; at least one reply recorded from the live API when a key is available (the test is skipped
      without `GEMINI_API_KEY`)
- [x] `docs/permissions.md` shows a three-level example (`d1` local, `gemini` hosted, then nothing or a chat model);
      the bake-off (CORE-124) can name a `gemini` backend as a candidate and fills in its cost per 1,000 decisions

## Progress (2026-11-22)

- Built: `core/decide/classify/gemini.go` (the client), `hosted.go` (the HTTP post, timeout and error handling it now
  shares with `SystemOne`; `parseAnswers` takes the API's label), `type: "gemini"` in `config.go`. Checked against
  the API docs on 2026-11-22: the yes/no answer is `noul` plus `confidence` (the confidence is not kept: a
  `BoolAnswer` is its probability), and a safety block is HTTP 400 with `{"error":{"code":"safety",…}}`.
- The input is always a list of blocks: the state as compact JSON in one `text` block, then `image` blocks (PNG,
  JPEG, WebP, HEIC, HEIF, GIF, BMP, TIFF). Checked before sending: question IDs, at most 1,000 questions, 255 options or
  levels, option names of at most 128 characters without leading or trailing spaces.
- larp's yes/no questions always have both criteria, so `noul` criteria are always sent.
- Tests: `gemini_test.go` against fixtures in `testdata/gemini/` (written from the docs' examples), errors, bad
  replies, rejections before sending, cancellation, timeout, network failure, settings loading; ten mutations of the
  client, all caught. `TestGeminiLive` runs only with `GEMINI_API_KEY` set and not `-short`;
  `LARP_GEMINI_RECORD=1` saves the live reply to `testdata/gemini/reply_live.json`. **Not run yet: no key.**
- Live, 2026-11-22: `TestGeminiLive` passes; the reply is recorded in `testdata/gemini/reply_live.json` and
  `TestGeminiRecordedReply` decodes it offline. The format matched the docs' examples; the first live run found an
  idle HTTP/2 connection left open (goleak), fixed in the test and in the eval's cleanup.
- Bake-off run 3 (`core/decide/testdata/bakeoff/REPORT.md`): d1 → Gemini at 0.7 has 90.0% tier accuracy (as d1 → local
  Qwen), p95 627 ms, about $0.009 per 1,000 decisions; Gemini alone 92.0%, $0.028. It found the eval's cost column
  wrong for tiered candidates (every token priced at every priced tier); fixed.

## Design notes

- **Reuse:** share `SystemOne`'s answer decoding and HTTP error handling; only the envelope, header, criteria keys and
  usage differ. If the shared code needs a hook for these, prefer a small `wireFormat` value over a second copy of the
  decoder.
- **Calibration:** `noul` stays within [0.01, 0.99], so `confidence` never reaches 1. A floor of 1 still always
  escalates, and the policy's floors should be set with that in mind.
- **Choice probabilities sum to 1 even when no option fits.** The permission tiers cover every case, so this is fine
  for `tier`; later hooks with open-ended choices should add a catch-all option.
- **Not used:** batch, caching, and flex or priority inference, which the API does not offer for this model.
- **Before shipping it as a default:** confirm current pricing and the free tier's terms on the pricing page
  (not verified word for word when this ticket was written), and whether free-tier inputs may be used for training,
  since the state includes the user's last messages and command arguments.

## Details

- **Sprint:** 17 (added 2026-11-21)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-090
- **Blocks:** CORE-124's hosted-candidate rerun
- **References:** https://aistudio.google.com/docs/decisions-api, https://aistudio.google.com/docs/models/gemini-decision-1,
  https://aistudio.google.com/docs/rate-limits, https://aistudio.google.com/docs/pricing; `DECISIONS.md` D-073, D-083;
  `core/decide/classify/systemone.go`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-125:`
