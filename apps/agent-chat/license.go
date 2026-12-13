// Package agentchat carries the integrated client's distribution notices.
package agentchat

import _ "embed"

//go:embed LICENSE
var License string

//go:embed NOTICE
var Notice string
