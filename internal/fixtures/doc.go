// Package fixtures is the single writer of the fixture manifest, which maps an
// argument list (minus its volatile flags) to stdout, stderr and an exit status,
// and the leak lint that checks committed sets. The fake backend replays a set;
// the recorder in tools/fixturerecord fills one.
//
// The only way in is Recorder.Record(argv, stdout, stderr, exit) with the raw
// output of the backend as bytes. Record scrubs in memory; nothing but scrubbed
// text is ever held for writing, and Write puts a whole set on disk, in a
// directory named FixturesDir, only after checking it again with the rules the
// lint applies.
//
// Scrubbing. Identifiers, addresses, names, subjects, bodies, file names, tokens
// and URLs become deterministic placeholders that keep the length and the
// character classes of the original (letters stay letters of the same case,
// digits stay digits, separators stay), so a placeholder identifier still passes
// an identifier's charset check. A placeholder is a pure function of kind and
// value, so the same value is the same placeholder in every run of one recording.
// Placeholder addresses and URLs sit on the reserved host example.test. The
// manifest lists every placeholder; the lint treats a listed one as scrubbed and
// anything else that looks like one of the kinds as a leak.
//
// What is recognised: in a JSON document every string value is scrubbed by its
// key (identifiers, secrets and addresses are told apart, a short list of plain
// keys such as mime_type is kept, and everything else counts as a name, so a
// field nobody has seen cannot carry prose into a fixture); e-mail and URL
// shapes; token shapes and secret contexts (found by asking internal/redact);
// quoted strings in other text; and every other occurrence of a value already
// seen. The stdout of a run that prints only a message body is replaced whole.
package fixtures
