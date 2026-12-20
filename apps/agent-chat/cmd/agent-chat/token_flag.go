package main

import (
	"flag"

	"github.com/agent-chat/agent-chat/internal/profile"
)

// Keep the runtime value out of the FlagSet, including its printable defaults.
func tokenFlag(fs *flag.FlagSet, target *string, usage string) *string {
	if target == nil {
		target = new(string)
	}
	*target = envOr(profile.Current.EnvKeys("TOKEN"), "")
	fs.Func("token", usage, func(value string) error {
		*target = value
		return nil
	})
	return target
}
