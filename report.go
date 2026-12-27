package validator

import updater "github.com/tim-riep/go-invoice-checker-updater"

// Report is the result of Validate. It can be stored as JSON.
type Report struct {
	Context Context `json:"context"`
	// Steps are in the order in which they belong: first the schema, then the
	// checks, each after those it requires. An invoice has passed only if all
	// of them have. If there is only the schema, no check applies to it, see
	// Context.
	Steps []Step `json:"steps"`
	// Warnings of the release in use. They must be shown with the result.
	Warnings []updater.Warning `json:"warnings"`
}

// Context says what an invoice was checked against, and why.
type Context struct {
	Release string `json:"release"` // such as v4.0
	Syntax  string `json:"syntax"`  // such as ubl-invoice
	// Identifiers are the different values the invoice has for BT-24, exactly
	// as written. Only a single one selects checks.
	Identifiers []string `json:"identifiers"`
	Country     string   `json:"country"`
	// CountryKnown says whether the release defines checks for the country. If
	// not, only the identifier has selected checks.
	CountryKnown bool `json:"countryKnown"`
	// Received is the date that selected the versions, 2006-01-02.
	Received string `json:"received"`
	// Skipped are checks that belong to the identifier or the country, but do
	// not apply.
	Skipped []Skipped `json:"skipped"`
}

// Skipped is a check that does not apply, and why.
type Skipped struct {
	Check  string `json:"check"`
	Reason string `json:"reason"`
}

// Kind says what a step checks against.
type Kind string

const (
	KindSchema Kind = "schema" // the official XSD of the syntax
	KindCheck  Kind = "check"  // the rules of a check, such as xrechnung
)

// Status is the outcome of a step.
type Status string

const (
	StatusPassed Status = "passed"
	StatusFailed Status = "failed" // there is at least one finding with SeverityError
	// StatusNotRun: the step applies, but was not run.
	StatusNotRun Status = "not-run"
)

// Step is one part of a validation.
type Step struct {
	Kind     Kind      `json:"kind"`
	ID       string    `json:"id"` // of the syntax or the check
	Version  string    `json:"version"`
	Name     string    `json:"name"`
	Status   Status    `json:"status"`
	Findings []Finding `json:"findings"` // in the order of the document
}

// Severity of a finding.
type Severity string

// SeverityError makes the invoice invalid. So far there is no other.
const SeverityError Severity = "error"

// Problem tells violations of the structure of a document apart.
type Problem string

const (
	ProblemMissing    Problem = "missing"    // Element is missing in the element at Path
	ProblemTooMany    Problem = "too-many"   // Element appears too often
	ProblemUnexpected Problem = "unexpected" // Element is not allowed there at all
	ProblemOrder      Problem = "order"      // Element is at the wrong position
)

// Finding is one violation.
type Finding struct {
	Severity Severity `json:"severity"`
	// Rule is what was violated. For the schema it is the rule of XML Schema,
	// such as cvc-datatype-valid.
	Rule    string `json:"rule"`
	Message string `json:"message"` // in English
	// Line and Col are the place in the invoice, counted from 1.
	Line int `json:"line"`
	Col  int `json:"col"`
	// Path leads to the element, by names without prefixes and positions:
	// /Invoice[1]/InvoiceLine[2]/ID[1].
	Path string `json:"path"`
	// Problem and Element are set if the structure is wrong. Element is the
	// one it is about, as {namespace}name.
	Problem Problem `json:"problem,omitempty"`
	Element string  `json:"element,omitempty"`
}
