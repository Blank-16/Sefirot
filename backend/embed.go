package main

import "embed"

//go:embed all:web
var webFiles embed.FS

//go:embed guides/agent-guide.md
var agentGuide string

//go:embed guides/user-preferences.md
var userPreferences string

//go:embed guides/welcome.html
var welcomeHTML string
