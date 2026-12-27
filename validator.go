// Package validator checks electronic invoices with the rules that
// github.com/tim-riep/go-invoice-checker-updater provides.
//
// So far it finds out which checks apply to an invoice and validates it against
// the official schema of its syntax. It does not run the checks themselves yet.
package validator

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"time"

	updater "github.com/tim-riep/go-invoice-checker-updater"
	"github.com/tim-riep/go-xslt/engine"
)

// Engine is what the validator can do, compared with the minEngine of the
// checks. The application passes it to the updater as updater.Config.Engine.
const Engine = "1.3"

// application is the kind of documents this package is for.
const application = updater.ApplicationInvoice

// Validator checks invoices. It is safe for concurrent use.
type Validator struct {
	updater *updater.Updater
	now     func() time.Time
	schemas sync.Map // see schema
}

// New returns a Validator that uses the release of u. It makes no requests.
func New(u *updater.Updater) (*Validator, error) {
	if u == nil {
		return nil, errors.New("validator: no Updater")
	}
	return &Validator{updater: u, now: time.Now}, nil
}

// Request is an invoice to check, and what the application knows about it.
type Request struct {
	Invoice []byte
	// Country is the country whose checks always apply, an ISO 3166-1 alpha-2
	// code such as DE. It is not guessed from the invoice.
	Country string
	// Received is the day the invoice was received. It selects the versions of
	// the checks. Only the date counts, in its own time zone. The zero Time
	// means today, in the local time zone.
	Received time.Time
}

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

// Validate finds out which checks apply to an invoice and validates it against
// the schema of its syntax. These checks apply:
//
//   - those for its identifier, BT-24;
//   - those the country always wants, unless one of the others requires them
//     already, in the version it names;
//   - all that these require.
//
// They are in the report with StatusNotRun, because their rules are not run
// yet.
//
// What is wrong with the invoice is in the report. An error means that there is
// none, for example a *MalformedError, an *UnknownSyntaxError or one that wraps
// updater.ErrNoRelease. If the schema has to be downloaded first and its
// licence has not been accepted, the error wraps a
// *updater.LicenseRequiredError; call Validate again with the answers.
func (v *Validator) Validate(ctx context.Context, r Request, answers ...updater.Answer) (*Report, error) {
	if !countryCode.MatchString(r.Country) {
		return nil, fmt.Errorf("country %q is not an ISO 3166-1 alpha-2 code such as DE", r.Country)
	}
	received := r.Received
	if received.IsZero() {
		received = v.now()
	}
	release, err := v.updater.Release(ctx)
	if err != nil {
		return nil, fmt.Errorf("release: %w", err)
	}
	doc, root, err := parse(r.Invoice)
	if err != nil {
		return nil, err
	}
	syntax, err := syntaxOf(release, root)
	if err != nil {
		return nil, err
	}
	report, err := plan(release, syntax, root, r.Country, received.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}

	version := schemaVersion(syntax)
	schema, err := v.schema(ctx, syntax.ID, version, answers)
	if err != nil {
		return nil, err
	}
	step := Step{Kind: KindSchema, ID: syntax.ID, Version: version.ID, Name: syntax.Name, Status: StatusPassed}
	if step.Findings, err = checkSchema(ctx, schema, doc); err != nil {
		return nil, err
	}
	if len(step.Findings) > 0 {
		step.Status = StatusFailed
	}
	report.Steps = append([]Step{step}, report.Steps...)
	return report, nil
}

// plan returns a report with the context and the checks that apply, none of
// them run.
func plan(release *updater.Release, syntax *updater.Syntax, root engine.Node, country, received string) (*Report, error) {
	if syntax.DocumentIdentifier == nil || len(syntax.Versions) == 0 {
		return nil, fmt.Errorf("release %s does not define enough about the syntax %s, a newer major is needed", release.Tag(), syntax.ID)
	}
	ids, err := identifiers(root, syntax.DocumentIdentifier)
	if err != nil {
		return nil, err
	}
	query := updater.Query{Application: application, Syntax: syntax.ID, Date: received, Country: country}
	if len(ids) == 1 {
		query.Identifier = ids[0]
	}
	selection, err := release.Select(query)
	if err != nil {
		return nil, err
	}
	items, err := release.Expand(selection.Items)
	if err != nil {
		return nil, err
	}
	report := &Report{
		Context: Context{
			Release:      release.Tag(),
			Syntax:       syntax.ID,
			Identifiers:  append([]string{}, ids...),
			Country:      country,
			CountryKnown: release.Country(country, application) != nil,
			Received:     received,
			Skipped:      []Skipped{},
		},
		Warnings: append([]updater.Warning{}, release.Warnings...),
	}
	for _, s := range selection.Skipped {
		report.Context.Skipped = append(report.Context.Skipped, Skipped(s))
	}
	for _, i := range items {
		report.Steps = append(report.Steps, Step{Kind: KindCheck, ID: i.Check, Version: i.Version,
			Name: release.Check(i.Check).Name, Status: StatusNotRun, Findings: []Finding{}})
	}
	return report, nil
}

// schemaVersion returns the version of a syntax to validate against. Nothing in
// an invoice tells its version, so it is the last one the release lists. So far
// there is only one.
func schemaVersion(s *updater.Syntax) *updater.SyntaxVersion {
	return &s.Versions[len(s.Versions)-1]
}

// Syntax recognises the syntax of an invoice, such as ubl-invoice,
// ubl-creditnote or cii, by the namespace and the name of its root element. It
// reads the whole document but does not say whether it is a valid invoice, nor
// which version of the syntax it has: the namespaces are the same in all.
//
// The syntaxes are those of the release in use, and no request is made. The
// result is shared and must not be changed.
//
// The error is a *MalformedError if the document is not well-formed XML and an
// *UnknownSyntaxError if it is no invoice of a known syntax. If there is no
// release to use, it wraps the error of the updater, such as
// updater.ErrNoRelease.
func (v *Validator) Syntax(ctx context.Context, invoice []byte) (*updater.Syntax, error) {
	release, err := v.updater.Release(ctx)
	if err != nil {
		return nil, fmt.Errorf("release: %w", err)
	}
	_, root, err := parse(invoice)
	if err != nil {
		return nil, err
	}
	return syntaxOf(release, root)
}

func syntaxOf(release *updater.Release, root engine.Node) (*updater.Syntax, error) {
	name := root.Name()
	s := release.SyntaxOf(name.Space, name.Local)
	if s == nil || s.Application != application {
		return nil, &UnknownSyntaxError{Namespace: name.Space, Root: name.Local}
	}
	return s, nil
}

// UnknownSyntaxError means that a document is XML but no invoice of a syntax
// that the release in use knows.
type UnknownSyntaxError struct {
	Namespace string // of the root element, may be empty
	Root      string // name of the root element without prefix
}

func (e *UnknownSyntaxError) Error() string {
	if e.Namespace == "" {
		return fmt.Sprintf("no known invoice syntax: root element %q without a namespace", e.Root)
	}
	return fmt.Sprintf("no known invoice syntax: root element %q in the namespace %q", e.Root, e.Namespace)
}
