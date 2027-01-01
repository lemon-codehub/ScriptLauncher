package launcher

import "errors"

// Store desktop preferences separately from remote access policy.
func (s *LauncherService) SetPreference(key, value string) error {
	switch key {
	case "desktop.theme", "desktop.sort", "desktop.logHeight":
	default:
		return errors.New("未知桌面设置")
	}
	_, err := s.db.Exec("INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}
