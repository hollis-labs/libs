// Package content holds the generic content envelope shared by producers and
// consumers of content items: an [Item] observed from a [Source], with its
// text, content-addressed [AttachmentRef]s, [Provenance], classification
// [Facet]s and [Revision].
//
// The package has no dependencies beyond the standard library and carries no
// delivery types: a producer imports nothing about destinations. Product
// specific shapes (reading state, collections, provider-specific records) are
// not part of it.
//
// The capture wire contract lives in the capture subpackage.
package content
