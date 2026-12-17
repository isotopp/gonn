# A handbook for peers: tickets

Derived from the approved [user stories](user-stories.md). The operator asked on 2026-12-17 to carry the epic through and to decide what comes up, so these tickets were not shown before the work.

```mermaid
flowchart TB
  T01["T-01 Handbooks side by side"] --> T02["T-02 Pages on the app"]
  T01 --> T03["T-03 Example program"]
  T03 --> T04["T-04 Client guide"]
  T05["T-05 Help link and messages"] --> T02
  T02 --> T06["T-06 Handout and links"]
  T04 --> T06
  T06 --> T07["T-07 Demo"]

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05 done
  class T06 inflight
  class T07 todo
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Commit |
|---|---|---|---|
| 🟢 [T-01: Handbooks side by side](#t-01) | US-01 | none | `9fe2ff7` |
| 🟢 [T-05: Help link and messages](#t-05) | US-04, US-10 | none | `75e86bb` |
| 🟢 [T-02: Pages on the app](#t-02) | US-02, US-03 | [T-01](#t-01), [T-05](#t-05) | `907de9a` |
| 🟢 [T-03: Example program](#t-03) | US-09 | [T-01](#t-01) | `e4a6232` |
| 🟢 [T-04: Client guide](#t-04) | US-05 to US-08 | [T-03](#t-03) | `41f45e9` |
| 🔶 [T-06: Handout and links](#t-06) | US-04 | [T-02](#t-02), [T-04](#t-04) | |
| 🟥 [T-07: Demo](#t-07) | all | [T-06](#t-06) | |

## Integration

- Branch `epic/peer-handbook`, started from `9f2969a` (`origin/main`, 2026-12-17). One agent works on the tickets in the order of the table, on this branch, with at least one commit for each.
- **Other work at the same time.** The epic `web-newsreader` changes `web/readers/`, `web/package.json` and, at its end, `docs/README.md`, chapter 10, `management-api.md` and the welcome page. Here, build only the peers' app (`npm run build:peers`), and keep changes to those pages small. Whichever epic merges second solves the conflicts.

<a id="t-01"></a>

### T-01: Handbooks side by side

US-01. The embedding in `docs/embed.go` gives each handbook its own tree. A first page at `docs/peer/README.md` is enough here.

**Done when** tests, written first, find a file in no handbook and one in two, and the test that follows every link passes with both handbooks.

<a id="t-05"></a>

### T-05: Help link and messages

The help link of US-04, and US-10. The link has a class and a name that a screen reader reads, and says that it opens a new tab.

**Done when** Vitest covers `429` with and without `Retry-After` and a login that takes longer than 12 seconds, `web/dist/peers` is rebuilt, and both were seen in a browser.

<a id="t-02"></a>

### T-02: Pages on the app

US-02 and US-03, as a few short pages in `docs/peer/`. Names of fields, buttons and messages are those of the app after T-05.

**Done when** the steps were done in a browser as written, and the list of messages was compared with the code.

<a id="t-03"></a>

### T-03: Example program

US-09, with what US-06 to US-08 ask of it: `docs/peer/examples/`, one Python file, standard library only. It comes before the guide, which quotes it.

**Done when** one daemon test, written first, runs it through show, add, a conflict, apply twice, and a wrong password that is not repeated. It is skipped where `python3` is missing.

<a id="t-04"></a>

### T-04: Client guide

US-05 to US-08 in `docs/peer/client/`, with the check that a quotation is the same as in the program.

**Done when** each example was run as printed against a daemon, and the errors that US-08 names were provoked.

<a id="t-06"></a>

### T-06: Handout and links

The rest of US-04.

**Done when** the searches named in US-04 find nothing twice.

<a id="t-07"></a>

### T-07: Demo

`demo.md` leads the operator through the new pages, the app, and the program.

**Done when** it was run as written, and `make check` and `make web-test` pass.
