// Package strange is a host-only fixture package whose clause name
// differs from its path's last element.
package strange

type Elem struct{}

type AliasElem = Elem
