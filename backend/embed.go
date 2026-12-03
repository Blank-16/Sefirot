package main

import "embed"

//go:embed all:web
var webFiles embed.FS

//go:embed guides/agent-guide.md
var agentGuide string
