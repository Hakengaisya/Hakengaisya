// Package agentchat embeds the distribution license and copyright notices
// for the standalone AgentChat binary.
package agentchat

import _ "embed"

//go:embed LICENSE
var LicenseText string

//go:embed NOTICE
var NoticeText string
