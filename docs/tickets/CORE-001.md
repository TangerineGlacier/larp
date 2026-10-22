# CORE-001: Monorepo scaffold: npm workspaces, packages/core, strict TS, ESM build

Labels: `core`, `area:infra`, `sprint-0`, `must-have`, `points:2`

## Description

Create the npm-workspaces root and the `@larp/core` package. TypeScript in strict mode, ESM, `NodeNext` module resolution, `erasableSyntaxOnly` (so examples run under Node's built-in type stripping), build to `dist/` with declarations. Set up the `exports` map for `.`, `./contracts` and `./testing`.

## Acceptance criteria

- [ ] Root `package.json` has `"workspaces": ["packages/*"]`, `"type": "module"`, `engines.node >= 22.18`
- [ ] `tsconfig.base.json` has `strict`, `noUncheckedIndexedAccess`, `exactOptionalPropertyTypes`, `verbatimModuleSyntax`, `erasableSyntaxOnly`
- [ ] `npm run build` emits `packages/core/dist/**/*.js` and `.d.ts`
- [ ] `exports` resolves `@larp/core`, `@larp/core/contracts`, `@larp/core/testing` from a scratch consumer package
- [ ] `.gitignore`, `.nvmrc` (22), `.editorconfig` committed

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** CORE-002, CORE-004, CORE-019
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-001:`
