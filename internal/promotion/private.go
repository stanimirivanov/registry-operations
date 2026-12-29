package promotion

import "fmt"

// Format keeps the recorded transport and verifier inputs out of diagnostics.
func (Offline) Format(s fmt.State, _ rune) { fmt.Fprint(s, "[private]") }

// Format hides package identities, grants and addresses.
func (Authority) Format(s fmt.State, _ rune) { fmt.Fprint(s, "[private]") }

// Format hides the exact enrollment and graph.
func (Replay) Format(s fmt.State, _ rune) { fmt.Fprint(s, "[private]") }

// Format hides the manifest, config and layer bytes.
func (Object) Format(s fmt.State, _ rune) { fmt.Fprint(s, "[private]") }

// Format hides executable and root snapshots.
func (Cosign) Format(s fmt.State, _ rune) { fmt.Fprint(s, "[private]") }
