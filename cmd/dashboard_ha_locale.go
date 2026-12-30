package cmd

import (
	"context"
	"strings"
)

// GetPreferredLanguage returns the language of the Home Assistant core
// configuration. The app has no access to the language of a user profile.
func (c *haWSClient) GetPreferredLanguage(_ context.Context) string {
	var config struct {
		Language string `json:"language"`
	}
	if err := c.call(map[string]any{"type": "get_config"}, &config); err != nil {
		return ""
	}
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(config.Language), "_", "-"))
}
