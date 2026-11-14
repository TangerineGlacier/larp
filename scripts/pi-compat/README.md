# Pi compatibility check

`check.mjs` opens a session file with **pi's own `SessionManager`** and prints what pi makes of it
(`entryCount`, name, thinking level, model, and one short line per message of the projected context).
`core/session/picompat_test.go` (build tag `picompat`) writes sessions with larp and compares pi's reading
with larp's. It proves the other half of CORE-065: larp's files open in pi, and larp's extras (message ids,
`cacheHint`, `sectionCacheHints`, the `branch` entry, `compaction.tokensAfter`/`compactor`) do not trouble it.

Run it against a checkout of pi (CI pins commit `ab74d46243e741e20077d244d30d2d673de40b5f`):

```bash
cd core
LARP_PI_DIR=/path/to/pi go test -tags picompat ./session -run TestPiOpensLarpSessions -v
```

No `npm install` is needed: pi's session manager only imports Node built-ins, files in the checkout, and two
functions from `@earendil-works/pi-ai`, which `loader.mjs` maps to the source files that define them. The
one npm package it imports, `cross-spawn`, is stubbed: the session manager never spawns a process. Node 22.19
or newer is required (it strips TypeScript types by default).

`LARP_NODE` names the Node binary (default `node`).
