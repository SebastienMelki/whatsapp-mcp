// Package harness provides ban-safety primitives for the WhatsApp
// integration suite: a per-run send cap, a circuit breaker fed by
// connection webhooks, a filesystem run lock guarding against
// auto-restart, randomized inter-send and inter-cluster jitter, and a
// golden-file normalizer that redacts volatile payload fields.
//
// Everything in this package is pure logic with no WhatsApp network
// calls, so *_test.go files here run WITHOUT the `integration` build
// tag and gate on unit-test CI.
package harness
