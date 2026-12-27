# go-invoice-checker-validator

Go library that checks electronic invoices with the rules from
[go-invoice-checker-updater](https://github.com/tim-riep/go-invoice-checker-updater).

**So far it finds out which checks apply to an invoice and validates it against
the official schema (XSD) of its syntax. It does not run the checks yet: they are
in the report as `not-run`.**

    go get github.com/tim-riep/go-invoice-checker-validator

## Use

The application sets up the updater, with `validator.Engine` as its engine, and
passes it in:

```go
u, err := updater.New(updater.Config{Store: store, Engine: validator.Engine})
v, err := validator.New(u)

report, err := v.Validate(ctx, validator.Request{
	Invoice:  invoice,
	Country:  "DE",
	Received: received, // zero: today
})
```

Updates and the confirmation of a new major stay between the application and the
updater. The validator uses the release in use.

The first validation of a syntax needs its schema. If the licence has not been
accepted yet, the error wraps a `*updater.LicenseRequiredError`, and nothing has
been downloaded. Show the text and call `Validate` again with the answers:

```go
var required *updater.LicenseRequiredError
if errors.As(err, &required) {
	for _, license := range required.Licenses {
		text, err := u.LicenseText(ctx, license)
		answers = append(answers, text.Answer(ask(text)))
	}
	report, err = v.Validate(ctx, request, answers...)
}
```

## Which checks apply

The application passes in the country, because an invoice does not tell it
reliably, and the day of receipt, which selects the versions. The validator reads
the identifier (BT-24) where the release says it is. Then these checks apply:

- those for the identifier, compared character by character;
- those the country always wants, unless one of the others requires them already,
  in the version it names;
- all that these require.

For Germany, received on 2026-12-27, with release v4.0:

| Invoice | Checks |
|---|---|
| XRechnung 3.0 | `en16931` 1.3.16, `xrechnung` 2.6.0 |
| EN 16931 | `en16931` 1.3.17 |
| unknown, missing or several different identifiers | `en16931` 1.3.17 |

`report.Context` shows what was found, `CountryKnown` whether the release defines
the country at all. If no check applies, the report has the schema only.

## Report

`report.Steps` has the schema and then the checks, each `passed`, `failed` or
`not-run`. A finding has rule, message, line, column and path. The schema reports
**all** violations, not only the first. The report can be written as JSON:

```json
{
  "severity": "error",
  "rule": "cvc-complex-type.2.4",
  "message": "element ram:Nonsense is not allowed in rsm:ExchangedDocument",
  "line": 10,
  "col": 5,
  "path": "/CrossIndustryInvoice[1]/ExchangedDocument[1]/Nonsense[1]",
  "problem": "unexpected",
  "element": "{urn:un:unece:uncefact:data:standard:ReusableAggregateBusinessInformationEntity:100}Nonsense"
}
```

`problem` is `missing`, `too-many`, `unexpected` or `order`, and is there only if
the structure is wrong. `report.Warnings` must be shown with the result.

## Syntax

`v.Syntax(ctx, invoice)` only recognises the syntax, by the namespace and the
name of the root element. The definitions come from the signed release; in v4.0
these are:

| Syntax | Root element | Namespace |
|---|---|---|
| `ubl-invoice` | `Invoice` | `urn:oasis:names:specification:ubl:schema:xsd:Invoice-2` |
| `ubl-creditnote` | `CreditNote` | `urn:oasis:names:specification:ubl:schema:xsd:CreditNote-2` |
| `cii` | `CrossIndustryInvoice` | `urn:un:unece:uncefact:data:standard:CrossIndustryInvoice:100` |

The version of the syntax is not recognised, because the namespaces are the same
in all versions. Only syntaxes of the application `invoice` count.

| Error | Meaning |
|---|---|
| `*MalformedError` | not well-formed XML, with line and column where known |
| `*UnknownSyntaxError` | XML, but no invoice of a known syntax |
| wraps `updater.ErrNoRelease` | no release has been confirmed yet |
| wraps `*updater.LicenseRequiredError` | the schema has to be downloaded, see above |

Files and addresses that a document names, for example in a DTD or in
`xsi:schemaLocation`, are never read.

## Tests

`go test ./...` needs no network. `testdata/release-v4.0.xml` is the published
release file, so the tests go through its real signature. `testdata/cii` has the
official schema of CII, unchanged and under the terms at the top of each file.
`VALIDATOR_LIVE=1 go test -run Live -v .` uses the real repository.

## License

Apache-2.0.
