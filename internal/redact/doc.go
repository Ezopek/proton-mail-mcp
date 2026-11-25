// Package redact decides what counts as a secret in a text: String masks
// JSON-quoted secrets, bearer and token-shaped strings, session identifiers and
// Proton link or share URLs. The fixture recorder and its leak lint use it to
// recognise secret shapes.
package redact
