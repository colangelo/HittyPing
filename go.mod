module github.com/colangelo/HittyPing

go 1.27.4

require (
	github.com/creack/pty v1.1.24
	github.com/quic-go/quic-go v0.67.0
	github.com/spf13/pflag v1.0.10
	golang.org/x/net v0.65.0
	golang.org/x/sys v0.51.0
)

require (
	github.com/quic-go/qpack v0.6.0 // indirect
	golang.org/x/crypto v0.62.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

// Older versions: no longer published on GitHub, and without the fixes since.
retract [v0.1.0, v0.14.0]
