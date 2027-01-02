# GOAPI working agreement

GOAPI is the Fiber v3 backend for the NUBO community and publishing platform. API behavior must suit multiple deployment types, not one site-specific installation.

Follow `AGENTS.md` in the sibling NUBO repository (`../nubo.git`) for roles, workflow, releases, deployment, and documents. Product decisions, code rules, and current status for both repositories live in its `docs/PRODUCT.md`, `docs/ENGINEERING.md`, and `docs/PROJECT_STATUS.md`. The rules below are specific to this repository.

- Work directly on `main`. Commit and push each coherent, validated work unit. Preserve unrelated user changes and avoid destructive Git operations.
- Run `gofmt` on changed Go files and run relevant tests plus `go test ./...` and `go vet ./...` when practical.
- Check frontend and mobile app contract effects whenever request, response, cookie, authentication, upload, or download behavior changes.
- Cross-board authorization, signup and password reset, refresh and download tokens, legacy passwords, and blocked-user checks come before feature work. Add regression tests for security and authentication fixes, and do not weaken authorization checks merely to preserve an invalid request pattern.
- Build the x86-64 Linux binary bundled with NUBO only through `./scripts/build-ubuntu22.sh`; do not replace it with a binary compiled directly on the host OS.
- This repository is public: keep real hosts, accounts, and paths only in the gitignored `.env.deploy*` files.
