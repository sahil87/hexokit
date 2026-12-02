// Package exhaustiveguard holds a test-only guard for `//exhaustive:enforce`
// switches. Under the repo's golangci-lint config (`default-signifies-exhaustive:
// true`) the directive does not change what `exhaustive` reports: a switch with a
// `default` passes whether or not it carries the directive. The directive marks a
// switch that must stay default-less so a new enum value breaks the build there;
// the guard test fails when such a switch regains a `default`.
package exhaustiveguard
