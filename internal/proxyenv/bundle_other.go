//go:build !windows

package proxyenv

// systemStore is nil: these systems keep their roots in a file
// (systemBundles).
var systemStore storeReader
