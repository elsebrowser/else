package main

import "github.com/elsebrowser/else/internal/lib/ipc"

// Keep engine-local names while sharing a single wire definition.
type submission = ipc.Submission
type request = ipc.Request
type event = ipc.Event
type timing = ipc.Timing
type run = ipc.Run
type tileGrid = ipc.TileGrid
type tileInfo = ipc.TileInfo
type tileStats = ipc.TileStats
type sourceView = ipc.SourceView
type sourceSpan = ipc.SourceSpan
type treeNode = ipc.TreeNode
type elementBox = ipc.ElementBox

const (
	concurrentTiles = ipc.ConcurrentTiles
	binaryGeometry  = ipc.BinaryGeometry
)
