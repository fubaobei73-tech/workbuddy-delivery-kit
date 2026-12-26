// Package buildinfo holds values injected at release build time.
package buildinfo

// Version is the user-facing version. Release builds set it with -ldflags.
var Version = "dev"

// Commit is the source revision. Release builds may set it with -ldflags.
var Commit = "unknown"
