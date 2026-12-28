# Service Callback & Rework Analyzer

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/): free, open-source software for micro and small businesses in India and the Philippines.

## What it does

A repair that fails again inside the warranty window means a free repeat visit. This tool:

- links each job to the most recent earlier visit on the same appliance: by asset ID, or by customer and model together when one of the two jobs has no asset ID;
- flags a **repair** visit inside your callback window (the last day included) as a callback, and charges it to the **earlier** visit, the one whose repair did not hold;
- shows the callback rate by technician, product model, fault code and spare part, using only jobs whose window has closed, with the job count beside every rate;
- builds a Pareto of root causes, with the vital few (the first 80 per cent) marked;
- imports a CSV of jobs and exports every job with its link as CSV.

## Who it's for

Service managers at appliance, aircon/HVAC and electronics repair firms.

## The rules it implements

No statute or regulation is applied, and none is cited.

| Rule | Where it comes from | Where it lives |
|---|---|---|
| Callback window, default 30 days, 1 to 730 allowed | The firm's own policy (usually its repair warranty). The default is a starting value, and the UI says so until the settings are saved. | `internal/callback/job.go` `Settings` |
| Minimum closed jobs to judge a group, default 10 | The firm's own choice | same |
| Rates in tenths of a per cent, rounded half up; running Pareto share from the running count | This tool | `internal/callback/analyze.go` `rate` |
| Import and export CSV layout | **This tool's own working layout**, not any published format | `internal/callback/csv.go` |

No web sources were used: there was no rule to look up.

## Install and run

```sh
go run . -addr 127.0.0.1:8080 -data ./service-callback-rework-analyzer-data.json
```

Go 1.25+, standard library only. Tests: `gofmt -l . && go vet ./... && go test ./...`.

The data file holds customer names or phones and technicians' work records. It is written with mode 0600, so only your user account (and an administrator) can read it. Nothing is sent anywhere. Export file names carry only the date.

## Scope and accuracy

- **How linking works.** A job links to the most recent earlier visit with the same asset ID. If either job lacks an asset ID, it links only when the customer and model both match. Two different asset IDs are never linked. Same-day visits are ordered by job number (JC-9 before JC-10), never by the order they were typed in.
- **Attribution.** A callback is charged to the immediately preceding visit, whatever its kind. A breakdown after a planned service counts against that service, not against an older repair.
- **Open windows.** A job dated within the window of the analysis date is left out of rates, because it cannot yet be judged. An analysis date after today is refused for the same reason.
- **Spelling.** Case, spaces and punctuation are ignored. Values one edit apart (two for keys of eight or more characters) are shown as look-alikes. Further differences ("A. Rao" and "Asha Rao") are not caught. The look-alike check compares at most 5,000 distinct values.
- **Job numbers** must be unique. Re-importing a file is refused whole, because a duplicate would read as a 0-day callback of itself.
- **Editing.** Jobs can be edited and deleted (this is an analysis register, not a statutory one), and every result is re-derived from the current data. A root cause or "unrelated" mark left on a job that is no longer a callback is listed, not silently applied. There is no audit trail of edits.
- **Not done:** callback cost in money, date-range filters, sync between devices, any network access.
