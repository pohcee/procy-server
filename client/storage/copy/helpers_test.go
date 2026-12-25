package copy

import "runtime"

func runtimeHasSymlinks() bool { return runtime.GOOS != "windows" }
