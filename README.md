![Laravel Go Quebec Vendors](banners/laravel-go-quebec-vendors.png)

# Laravel Go Quebec Vendors

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-quebec-vendors?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-quebec-vendors/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-quebec-vendors/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-quebec-vendors/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-quebec-vendors?style=flat-square)](LICENSE.md)

Vendor register under Quebec Law 25 for [Laravel for Go](https://go.laravel.com): the service providers and third parties you communicate personal information to, the written contract terms of s. 18.3, the privacy impact assessment before communicating outside Quebec (s. 17), periodic reviews and offboarding. `Issues` tells what each vendor still owes.

Go port of [jeffersongoncalves/laravel-quebec-vendors](https://github.com/jeffersongoncalves/laravel-quebec-vendors).

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.
>
> This module gives you tooling. It does not make you compliant on its own.

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-quebec-vendors
```

```go
import "github.com/jeffersongoncalves/laravel-go-quebec-vendors"

laravel.Options{
	Packages: []laravel.Package{quebecvendors.New()}, // quebec_vendors migration + quebec:vendors
}
```

`quebecvendors.New(func(cfg *quebecvendors.Config){ ... })` changes the contract checklist (6 items of s. 18.3: confidentiality measures, mandate only, no retention, incident notice, verification, and `outside_quebec_protection`, which only counts outside Quebec), the review intervals (`ReviewMonths`: low 36, medium 24, high 12) or the locations that count as Quebec (`Home`: `QC`). Any other location (another province or a country) is outside Quebec.

## Usage

```go
signed := must(date.Parse("2026-01-10"))
checklist := db.NewJSON(map[string]bool{"mandate_only": true})
hosting := quebecvendors.Vendor{Name: "CloudBox", Role: quebecvendors.ServiceProvider, Location: "US",
	Risk: quebecvendors.High, DpaSignedAt: &signed, DpaChecklist: &checklist}
model.Create(ctx, &hosting)

vendors := quebecvendors.From(ctx)
vendors.Issues(ctx, hosting)                 // [agreement_incomplete assessment_missing]
vendors.MissingChecklistItems(hosting)       // keys not ticked
vendors.IsOutsideQuebec(hosting)
vendors.NextReviewAt(hosting)

quebecvendors.MarkReviewed(ctx, &hosting)
quebecvendors.Terminate(ctx, &hosting)       // then it only owes the data return
quebecvendors.ConfirmDataReturned(ctx, &hosting)
quebecvendors.Active(ctx)
vendors.Report(ctx, true)                    // only vendors with issues
```

Third parties (`quebecvendors.ThirdParty`) need no contract; outside Quebec they still need the assessment (`PiaCompletedAt`).

```bash
your-app quebec:vendors [--issues] [--json]
```

Errors come back as `error` (query errors). Differences from the PHP package: the checks are methods of the registered package (they need its config), and review intervals are in months.

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
