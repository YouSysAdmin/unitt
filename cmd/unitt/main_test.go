package main

import (
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestVersion(t *testing.T) {
	info := &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}}
	assert.Equal(t, "v2.0.0-abc", version("v2.0.0-abc", info))
	assert.Equal(t, "v1.2.3", version("", info))
	assert.Equal(t, "unknown", version("", &debug.BuildInfo{}))
	assert.Equal(t, "unknown", version("", nil))
}
