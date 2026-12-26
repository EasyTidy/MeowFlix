//go:build headless

package main

// headlessBuild is true in builds without the Flutter desktop shell. The
// loopback HTTP API stays available; shell discovery, self-heal downloads and
// shell-installing updates are disabled.
const headlessBuild = true
