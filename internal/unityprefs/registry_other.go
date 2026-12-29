//go:build !windows

package unityprefs

import "errors"

func Find(vendor, product string) (string, bool) {
	return "", false
}

func Inspect(key string) (Info, error) {
	return Info{}, errors.New("Unity PlayerPrefs 注册表存档只支持 Windows")
}

func WriteSnapshot(key, destDir string) error {
	return errors.New("Unity PlayerPrefs 注册表存档只支持 Windows")
}

func RestoreSnapshot(key, snapshotDir string) error {
	return errors.New("Unity PlayerPrefs 注册表存档只支持 Windows")
}

func Delete(key string) error {
	return errors.New("Unity PlayerPrefs 注册表存档只支持 Windows")
}
