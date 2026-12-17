# unified-go-client

[![Go Reference](https://pkg.go.dev/badge/github.com/flexera-public/unified-go-client.svg)](https://pkg.go.dev/github.com/flexera-public/unified-go-client)
[![test](https://github.com/flexera-public/unified-go-client/actions/workflows/test.yml/badge.svg)](https://github.com/flexera-public/unified-go-client/actions/workflows/test.yml)

Go client for the Flexera One unified API. Generated from the [unified-openapi](https://github.com/flexera-public/unified-openapi) spec using [oapi-codegen](https://github.com/oapi-codegen/oapi-codegen).

## Experimental Project

This project is currently considered **experimental**.

While we intend to minimize disruption, breaking changes may occur as we continue to evolve the design, APIs, and implementation. **Until the project reaches a stable v1.0.0 release, backward compatibility is not guaranteed.**

We welcome feedback and contributions, but recommend evaluating the current level of stability before adopting this project in production environments.

## Import

```go
import flexera "github.com/flexera-public/unified-go-client"
```

## Quick start

```go
import (
    "os"

    flexera "github.com/flexera-public/unified-go-client"
)

helper, err := flexera.NewAuthHelper(flexera.AuthHelperConfig{Zone: flexera.ZoneNAM})
if err != nil {
    panic(err)
}

client, err := helper.NewOAuthClientWithResponses(
    flexera.OAuthConfig{RefreshToken: os.Getenv("FLEXERA_NAM_REFRESH_TOKEN")},
)
if err != nil {
    panic(err)
}

_ = client
```



## FNMS report workflows and streaming downloads

Hand-written `ClientWithResponses` helpers complement the generated FNMS methods:

- `FnmsStartReportExecution(ctx, orgID, reportID, params, editors...)` returns a job ID (including the documented 409 existing-job response).
- `FnmsWaitReportExecution(ctx, orgID, reportID, jobID, pollOptions, editors...)` waits for completion; `FnmsExecuteReport(ctx, orgID, reportID, params, pollOptions, editors...)` combines both steps. Results remain paged: retrieve them with the generated `FnmsReportExecuteAsyncRetrieveWithResponse`.
- `FnmsStartReportExport(ctx, orgID, reportID, params, editors...)` returns an export ID; `FnmsWaitReportExport(ctx, orgID, exportID, pollOptions, editors...)` polls it. `FnmsExportReport(ctx, orgID, reportID, params, pollOptions, editors...)` combines both steps and returns `*FnmsExportStatus`.
- `FnmsDownloadFile(ctx, orgID, filename, writer, downloadOptions, editors...)` resolves the File_show 303 Location and streams the file.
- `FnmsDownloadReportExport(ctx, path, writer, downloadOptions, editors...)` streams a completed export's Path. Both downloads return `(int64, error)`, including partial bytes written on failure; neither buffers the file or closes your writer.

```go
filters := map[string]interface{}{"DeviceName": "server-01"} // report-specific keys
poll := &flexera.FnmsPollOptions{Interval: time.Second, Timeout: 3 * time.Minute}
execution, err := client.FnmsExecuteReport(ctx, orgID, reportID,
    &flexera.FnmsReportExecuteAsyncParams{FilterParams: &filters}, poll)
if err != nil { return err }
page, err := client.FnmsReportExecuteAsyncRetrieveWithResponse(ctx, orgID,
    reportID, execution.JobId, nil) // first page; use Page for subsequent pages
if err != nil { return err }
_ = page

format := flexera.FnmsReportExportReportParamsAccept("text/csv")
export, err := client.FnmsExportReport(ctx, orgID, reportID,
    &flexera.FnmsReportExportReportParams{FilterParams: &filters, Accept: &format}, poll)
if err != nil { return err }
if export.Status == flexera.FnmsExportStatusStatusNoDataFound { return nil }
_, err = client.FnmsDownloadReportExport(ctx, *export.Path, outputWriter, nil)
return err
```

FilterParams remains an object, serialized by the generated methods as deep-object
query parameters (`filterParams[DeviceName]=server-01`), not a JSON string or request
body. Supply only keys supported by the chosen report. Export Accept selects the
report format inside the ZIP; the helpers do not unzip or reinterpret results.
Exports are available for one hour according to the API specification.

Polling defaults to a 2-second interval and a 5-minute timeout, honors context
cancellation, and returns the last status alongside errors. HTTP/decoding errors,
`Errored`, and unknown statuses fail immediately; `No data found` is a successful
terminal export without a file. Combined start/wait helpers bound the entire
workflow. Negative polling durations or redirect limits are rejected.

Downloads require the generated `*Client` underneath `ClientWithResponses` and
an API `*http.Client` (possibly wrapped by the SDK OAuth, retry, or user-agent
doers). Unknown API doers are rejected rather than risking automatic credential
forwarding. The initial same-origin export Path may use API authentication;
File_show's Location and **every redirect destination** use a separate,
unauthenticated client, with no API editors or cookies. Customize its TLS/proxy/
timeout via `FnmsDownloadOptions.HTTPClient`, whose transport must not inject
credentials. The default redirect limit is 10; non-2xx downloads, malformed
Locations, URL credentials, HTTPS-to-HTTP redirects, writer errors, and redirect
loops fail. Use a context deadline to bound downloads. Do not log signed Paths.

## Authentication helpers

The client includes helpers for common authentication patterns:

- static bearer tokens via `WithBearerToken`
- OAuth refresh tokens via `OAuth2Doer`
- shared token refresh across multiple clients via `SharedTokenSource`
- higher-level zone-aware helpers via `AuthHelper`

Common environment variables used in examples:

- `FLEXERA_NAM_REFRESH_TOKEN`
- `FLEXERA_CLIENT_ID`
- `FLEXERA_CLIENT_SECRET`

## User-Agent

Clients built with `NewClientWithResponsesForAuth` or `AuthHelper` (including OAuth token requests) send
`flexera-unified-go-client/<version> (<git rev>; [dirty;] <go version>; <os>/<arch>)` by default. The version comes
from `-ldflags "-X github.com/flexera-public/unified-go-client.Version=..."`, else the Go build info (module version / VCS stamp), else `devel`.

Override it with `WithUserAgent("my-app/1.0")`, or keep the default and identify your app with
`WithUserAgentProduct("flexera-cli", "1.2.3")`. A `User-Agent` set on an individual request always wins.
Bare `NewClient`/`NewClientWithResponses` users can add `WithDefaultUserAgent()`.

## Offline API metadata

Use `OperationIDs()`, `OperationMetadata(operationID)`, and
`ComponentMetadata("#/components/schemas/Name")` to inspect the API contract
without constructing a client, authenticating, or accessing the network.

```go
operation, found, err := flexera.OperationMetadata("Saas_Usage_Message_Query_index")
if err != nil {
    panic(err)
}
if !found {
    panic("operation not present in the pinned specification")
}
// Definition is the original OpenAPI operation JSON, including descriptions,
// requestBody, responses, named examples, deprecation, and extensions.
// Parameters includes inherited parameters with operation-level overrides.
_ = operation.Definition
_ = operation.Parameters
```

The registry embeds the same committed `unified-openapi/openapi3.json` used for
client generation; it requires no second generated metadata artifact. Returned
JSON is copied and retains numeric precision. Component references stay local
and unexpanded; resolve them explicitly with `ComponentMetadata`. These are
raw upstream annotations, **not sanitized or validated executable requests**.
Consumers displaying examples must apply their own sensitive-value policy.
CLI flag names and configuration sources are intentionally not SDK metadata.

## Development

Run the standard validation checks:

```sh
make vet
make build
make test
```

## Releasing

Tag the commit and push:

```sh
git tag v0.1.0
git push origin v0.1.0
```

The GitHub Actions release workflow will run tests and create the GitHub Release. The Go module proxy at `proxy.golang.org` will index the module automatically once the tag is publicly accessible.

## Regenerating the client

The client code (`client_gen_*.go`) is generated from the Flexera One unified
OpenAPI spec. Generated declarations are split by source specification and then
by concern (`models`, `operations`, and `responses`), while shared client
infrastructure remains in `client_gen_core.go`. The generated
`client_gen_manifest.json` maps each file back to its source spec and exported
declarations. `client_extensions_manifest.json` provides the equivalent
inventory for hand-written root-package declarations. The generated-vs-
hand-written file contract these manifests depend on is described below.

The client uses a tracked, immutable `unified-openapi/openapi3.json` snapshot.
Its `PIN` file records the upstream `main` commit and the snapshot SHA-256;
the adjacent `specs.yaml` preserves the namespace metadata needed for client
generation.

`FinopsOnboardingEnterpriseIndexResponse.UpdatedAt` is a string rather than a
`time.Time`: the API can return either an RFC 3339 timestamp or an empty string.
This is a breaking type change for callers of the processing-history index.

To regenerate after the snapshot changes:

```sh
# Regenerate from the committed unified-openapi/openapi3.json:
make generate-client
```

Regeneration does not fetch upstream specs. To update the pinned snapshot to
the current upstream `main`, run `make update-unified-openapi`; use
`make update-unified-openapi REF=<branch>` to review another upstream branch.
The target resolves the branch to a commit before downloading, so every
committed snapshot remains reproducible.

To update Go dependencies and regenerate the client together:

```sh
make all
```

The scheduled/manual `refresh-client` workflow pins the latest upstream `main`
snapshot and regenerates/tests the client, then updates Go dependencies and
regenerates/tests again, so failures are attributable to either the spec or a
dependency. It compares the exported API against the previous commit with
`apidiff`; incompatible changes are listed in the pull request body and the
pull request is labeled `breaking-change`.

Generation first runs `oapi-codegen` once to preserve its normal package-wide
behavior, then `cmd/split-client` partitions the resulting Go syntax tree.
Running generation twice with the same inputs must produce no changes.

Enum constants are always prefixed with their type name
(`compatibility.always-prefix-enum-values` in `config.yaml`), for example
`FinopsCustomizationsRuleBasedDimensionConditionTypeAnd`. Without this,
`oapi-codegen` only prefixes values whose short names collide elsewhere in the
spec, so unrelated upstream changes could rename existing constants.

## Service inventory and migration

The official upstream `main` snapshot pinned at
`383e60c23f0b38fc14bc06faab4cf6b3231b6207` contains 365 paths and
570 operations. The following inventory counts paths/operations in
`unified-openapi/openapi3.json`; all listed methods are generated in the
root `flexera` package (`client_gen_*.go`).

| Service (source ID) | Paths | Operations | Generated method prefix |
|---|---:|---:|---|
| Authentication (Okta token) | 1 | 1 | `Auth` |
| Bill Analysis (`rightscale-bill-analysis`) | 26 | 43 | `BillAnalysis` |
| Bill Upload (`rightscale-bill-upload`) | 4 | 6 | `BillUpload` |
| Billing Center (`rightscale-billing-center`) | 11 | 16 | `BillingCenterService` |
| Budget (`flexera-budget-v1`) | 4 | 7 | `Budget` |
| Credentials (`flexera-cred-v2`) | 20 | 52 | `Cred` |
| Data Inventory (`flexera-data-inventory-v1`) | 2 | 3 | `Divnt` |
| FinOps Billing (`flexera-finops-billing-v1`) | 19 | 38 | `FinopsBilling` |
| FinOps Customizations (`flexera-finops-customizations-v1`) | 10 | 25 | `FinopsCustomizations` |
| FinOps Onboarding (`flexera-finops-onboarding-v1`) | 31 | 47 | `FinopsOnboarding` |
| GraphQL (`flexera-graphql-v1`) | 2 | 2 | `Graphql` |
| IAM (`flexera-iam-v1`) | 80 | 129 | `Iam` |
| Optima Recommendations (`rightscale-optima-recommendations`) | 2 | 2 | `OptimaRecommendations` |
| Policy (`flexera-policy-v1`) | 33 | 51 | `Policy` |
| Risk (`flexera-risk-v1`) | 53 | 53 | `Risk` |
| SaaS (`flexera-saas-v1`) | 43 | 70 | `Saas` |
| Unified Onboarding (`flexera-unified-onboarding-v1`) | 15 | 16 | `Uobs` |
| IT Visibility (`flexera-vis-v2`) | 7 | 7 | `Vis` |

### Service lookup

The unified spec records the owning service of every operation
(`x-flexera-service`) and a service registry (`x-flexera-services`).
`client_gen_services.go` is generated from them:

```go
svc, ok := flexera.ServiceOf("BillAnalysis_costs_aggregated") // flexera.ServiceBillAnalysis, true
info, _ := flexera.LookupService(svc)                          // info.Title == "Bill Analysis"
for _, s := range flexera.Services() { fmt.Println(s.ID, s.Title, s.Tags) }
```

To test unpublished upstream spec changes, import a local unified-openapi
worktree with `./scripts/update-unified-openapi --local ../unified-openapi`
(the PIN records `source=local-working-tree`), then `make generate`.

The old separately generated `service/{budget,cred,finops_customizations,
finops_onboarding,graphql,policy,saas}/v*` and
`rightscale/{bill_analysis,billing_center_service,global_resource_service,
optima_recommendations}` packages have been removed. Migrate imports to the
root package and use its prefixed request methods and model types, e.g.
`OptimaRecommendationsRecommendationsIndexWithResponse`,
`BillAnalysisCostsAggregatedWithResponse`, and
`BillingCenterServiceBillingCentersIndexWithResponse`. The
`service/optima` bundle is also removed: use one root
`ClientWithResponses` instead. Construct it with
`NewClientWithResponsesForAuth` or supply `WithOptimaRouting` when using
`NewClientWithResponses`, so Optima paths reach the correct host.
`anomaly.New` now accepts the root client. The undocumented GraphQL
`GenerateQuery` extension has moved to the root client; it is still
hand-written because the upstream artifact does not describe that endpoint.

**Upstream gaps:** `rightscale-governance` is configured in upstream
`generator/specs.yaml` but is excluded from its merge (35 paths / 47
operations in the separate Swagger source). Its standalone
`rightscale/governance` client remains until upstream includes it. The Bill
Analysis entry above is generated from the official merged artifact, but its
*upstream source* is a manually curated subset rather than a published service
specification.

## Generated vs. hand-written files

This repo mixes generated client code with hand-written helpers, in the root
package and in each `service/*`/`rightscale/*` sub-package. The distinction
is load-bearing, not cosmetic: downstream tooling (e.g. `flexera-cli`'s
`make check-client-coverage`) classifies every exported declaration as
"generated" or "hand-written" purely by checking for the standard header, in
order to flag hand-written additions (new CLI-relevant capabilities) that
don't show up in `unified-openapi/openapi3.json` and so can't be caught by
spec-diffing alone.

This is a **contract**, not an accident of `oapi-codegen`'s defaults:

- Every generated file, in the root package and in every `service/*`/
  `rightscale/*` sub-package, MUST start with the standard
  `// Code generated ... DO NOT EDIT.` header (oapi-codegen emits this by
  default; preserve it if you ever hand-edit a generator template or
  post-processing step).
- Every hand-written file MUST NOT have that header, even if it lives
  alongside generated files in the same package (e.g. `oapi-codegen.go`'s
  `//go:generate` stub, `client_extensions.go`, `compat.go`).
- In the root package, generated files are also named `client_gen_*.go` and
  are inventoried by the generator-maintained `client_gen_manifest.json`.
  Hand-written root-package files are inventoried by
  `client_extensions_manifest.json` (see below); both are regenerated by
  `make generate-client` and must be committed alongside any change to
  root-package `.go` files.
- `generated_header_test.go` enforces the naming/header pairing above across
  the whole repo (root and all sub-packages) — it fails if any generated
  file is missing the header or any hand-written file has one.

Whenever you add, rename, or remove an exported root-package declaration
in a hand-written file, run `make generate-client` and commit the resulting
diff to `client_extensions_manifest.json` along with your change.

Generation uses the pinned oapi-codegen's upstream templates. The
`cmd/client-docs` post-processor adds documentation from the pinned OpenAPI
snapshot before splitting; it verifies that the generated Go AST is unchanged.
Operation name mapping is checked during regeneration so generator naming
changes fail instead of silently attaching documentation to the wrong API.

## License

Copyright 2024-2026 Flexera Software LLC.

Licensed under the [Apache License 2.0](LICENSE).
