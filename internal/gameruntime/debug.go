package gameruntime

import "sync/atomic"

var debugLogging atomic.Bool

// SetDebugLogging turns on the extra game-side logging that the launcher's
// --debug flag asks for: on Linux, Wine's loader messages in the instance's
// wine-launch.log, which name a DLL that a mod fails to load.
func SetDebugLogging(on bool) { debugLogging.Store(on) }

// DebugLogging reports whether --debug was given.
func DebugLogging() bool { return debugLogging.Load() }
