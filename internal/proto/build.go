package proto

import (
	"runtime/debug"
	"sync"
)

// BuildOverride, when set at link time, replaces the detected build id:
//
//	go build -ldflags "-X github.com/Rik-Stokmans/wildcall/internal/proto.BuildOverride=v0.1.0-a1b2c3d" ./cmd/wildcall
var BuildOverride string

var (
	buildOnce sync.Once
	buildID   string
)

// BuildInfo identifies this engine build for bug reports (Welcome.Build). In order:
// BuildOverride; the VCS revision Go stamped into the binary (first 7 hex digits,
// "+dirty" when the tree had local changes); the main module version when it is a
// real version; else "dev".
func BuildInfo() string {
	buildOnce.Do(func() {
		buildID = detectBuild(BuildOverride, debug.ReadBuildInfo)
	})
	return buildID
}

func detectBuild(override string, read func() (*debug.BuildInfo, bool)) string {
	if override != "" {
		return override
	}
	bi, ok := read()
	if !ok || bi == nil {
		return "dev"
	}
	rev, dirty := "", false
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev != "" {
		if len(rev) > 7 {
			rev = rev[:7]
		}
		if dirty {
			rev += "+dirty"
		}
		return rev
	}
	if v := bi.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	return "dev"
}
