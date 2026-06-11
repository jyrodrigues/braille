---
id: "00052"
title: Migrate build tooling from Makefile to justfile
state: done
priority: 1
parent: "00000"
domains:
    - braille-architecture
files:
    - Makefile
    - README.md
    - TESTING.md
    - PROTOCOL.md
    - .goreleaser.yaml
    - task-manager/domain-knowledge/braille-architecture.md
history:
    - at: 2026-06-10T20:00:04.470190655-03:00
      commit: 1850f3f
      change:
        - created
      editor: 4ada2e3e-6e66-40ed-ace4-b5409085bbce
    - at: 2026-06-10T20:00:07.890056561-03:00
      commit: 97e63c9
      change:
        - claimed
      editor: 4ada2e3e-6e66-40ed-ace4-b5409085bbce
    - at: 2026-06-11T02:50:03.423936601-03:00
      commit: 14416fd
      change:
        - state:done
      editor: 4ada2e3e-6e66-40ed-ace4-b5409085bbce
completion-summary: 'Migrated build tooling from Makefile to justfile. Created ./justfile with recipes build/install/test/vet/fmt/clean, preserving CGO_ENABLED=0 static builds, version stamping via git describe, and PREFIX/BINDIR/GOBIN install-dir resolution. Deleted the Makefile. Updated all build-tool references (make -> just) in README.md, TESTING.md, PROTOCOL.md, .goreleaser.yaml, and the braille-architecture domain knowledge (kept the English ''make braille-server runnable'' heading that plugin/README.md anchors to). Diverged from the original task body per owner request during the session: (1) bare ''just'' lists recipes via a private _default recipe; (2) ''install'' now depends on ''build'' and copies the freshly-built binaries from ./bin instead of recompiling; (3) each recipe carries a doc comment so ''just --list'' shows a one-line explanation per command. Verified all six recipes run green and install honors PREFIX. No CI workflows exist to update.'
---
Replace the root Makefile with a justfile and adopt 'just' as the build tool going forward. 'just' v1.51 is already installed at /usr/local/bin/just.

Steps:
1. Create ./justfile mirroring every Makefile target/var: build, install, test, vet, fmt, clean. Preserve behavior: CGO_ENABLED=0, LDFLAGS='-s -w -X main.version=VERSION' where VERSION=git describe --tags --always --dirty (fallback 'dev'), BINDIR logic (PREFIX/bin else $GOBIN else $(go env GOPATH)/bin), 'install' prints the install location. Keep the explanatory header comments.
2. Delete the Makefile.
3. Update all doc references from make->just: README.md (make install/make build -> just install/just build; the tree-listing line 'Makefile ... build/install/test/vet/fmt/clean'), TESTING.md (make test, make install, make build references), PROTOCOL.md (Makefile tree line ~655), .goreleaser.yaml header comment (Makefile/make build/make install), task-manager/domain-knowledge/braille-architecture.md line 101 ('(or make install)').

Do NOT touch the TESTING.md heading '### 2. Host — make braille-server runnable' (English 'make', and plugin/README.md anchors to it). Do NOT touch Go builtin make() calls in *.go.

Acceptance: 'just build' and 'just test' run successfully; no Makefile remains; no stale 'make install/build/test' references to the build tool in docs.
