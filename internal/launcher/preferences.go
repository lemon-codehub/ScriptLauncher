package launcher

import (
	"errors"
	"strconv"
)

const savePreference = "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value"

var displayDefaults = map[string]string{
	"desktop.theme": "system", "desktop.sort": "group", "desktop.logHeight": "192",
	"desktop.showUsage": "true", "desktop.showCounts": "true", "desktop.cardSize": "medium",
	"desktop.viewMode": "card",
}

func validDisplaySetting(key, value string) bool {
	switch key {
	case "desktop.theme":
		return value == "system" || value == "dark" || value == "light"
	case "desktop.sort":
		return value == "group" || value == "frequency"
	case "desktop.logHeight":
		h, err := strconv.Atoi(value)
		return err == nil && h >= 100 && h <= 800
	case "desktop.cardSize":
		return value == "small" || value == "medium" || value == "large"
	case "desktop.viewMode":
		return value == "card" || value == "list"
	case "desktop.showUsage", "desktop.showCounts":
		return value == "true" || value == "false"
	}
	return false
}

// Store desktop preferences separately from remote access policy.
func (s *LauncherService) SetPreference(key, value string) error {
	switch key {
	case "desktop.theme", "desktop.sort", "desktop.logHeight", "desktop.showUsage", "desktop.showCounts", "desktop.cardSize", "desktop.viewMode", "desktop.resident", "desktop.shortcut":
	default:
		return errors.New("未知桌面设置")
	}
	_, err := s.db.Exec(savePreference, key, value)
	return err
}
