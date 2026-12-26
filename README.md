# go-invoice-checker-validator

Go library that checks electronic invoices with the rules from
[go-invoice-checker-updater](https://github.com/tim-riep/go-invoice-checker-updater).

**So far it only recognises the syntax of an invoice. It runs no checks yet.**

    go get github.com/tim-riep/go-invoice-checker-validator

## Use

The application sets up the updater, with `validator.Engine` as its engine, and
passes it in:

```go
u, err := updater.New(updater.Config{Store: store, Engine: validator.Engine})
v, err := validator.New(u)

syntax, err := v.Syntax(ctx, invoice)
fmt.Println(syntax.ID, syntax.Name) // ubl-invoice UBL Invoice
```

Updates, the confirmation of a new major and licences stay between the
application and the updater. The validator uses the release in use and makes no
requests of its own.

## Syntax

A syntax is recognised by the namespace and the name of the root element. The
definitions come from the signed release; in v4.0 these are:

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

Files and addresses that a document names, for example in a DTD, are never read.

## Tests

`go test ./...` needs no network. `testdata/release-v4.0.xml` is the published
release file, so the tests go through its real signature.

## License

Apache-2.0.
