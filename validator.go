// Package validator checks electronic invoices with the rules that
// github.com/tim-riep/go-invoice-checker-updater provides.
//
// So far it recognises the syntax of an invoice. It runs no checks yet.
package validator

import (
	"context"
	"errors"
	"fmt"

	updater "github.com/tim-riep/go-invoice-checker-updater"
)

// Engine is what the validator can do, compared with the minEngine of the
// checks. The application passes it to the updater as updater.Config.Engine.
const Engine = "1.2"

// application is the kind of documents this package is for.
const application = updater.ApplicationInvoice

// Validator checks invoices. It is safe for concurrent use.
type Validator struct {
	updater *updater.Updater
}

// New returns a Validator that uses the release of u. It makes no requests.
func New(u *updater.Updater) (*Validator, error) {
	if u == nil {
		return nil, errors.New("validator: no Updater")
	}
	return &Validator{u}, nil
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
	root, err := rootOf(invoice)
	if err != nil {
		return nil, err
	}
	return syntaxOf(release, root)
}

func syntaxOf(release *updater.Release, root name) (*updater.Syntax, error) {
	s := release.SyntaxOf(root.namespace, root.local)
	if s == nil || s.Application != application {
		return nil, &UnknownSyntaxError{Namespace: root.namespace, Root: root.local}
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
