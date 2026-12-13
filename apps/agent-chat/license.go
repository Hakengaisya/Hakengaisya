// Package agentchat carries the integrated client's distribution notices.
package agentchat

import _ "embed"

//go:embed LICENSE
var LicenseText string

//go:embed NOTICE
var NoticeText string
