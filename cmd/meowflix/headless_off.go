//go:build !headless

package main

// headlessBuild is false in the standard build, which ships the Flutter
// desktop shell and downloads it on first run when missing.
const headlessBuild = false
