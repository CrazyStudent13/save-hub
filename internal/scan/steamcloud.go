package scan

import (
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

// attachSteamCloud 处理「真正的存档只存在 Steam 云存档本地缓存里」的游戏：
// 候选目录里没有像存档的文件（只有配置、日志或引擎全局数据），而
// userdata\<账号>\<AppID>\remote 里有存档时，把路径换到 remote，
// 并把原来的路径记下来，供刷新时认领旧条目。
func attachSteamCloud(cands []Candidate, root string) {
	if root == "" {
		return
	}
	remotes := steamCloudRemotes(root)
	for i := range cands {
		c := &cands[i]
		if c.SteamAppID == "" || c.preset || HasSaves(c.Path) {
			continue
		}
		remote := remotes[strings.ToLower(c.SteamAppID)]
		if remote == "" || !HasSaves(remote) {
			continue
		}
		c.MovedFrom = append(c.MovedFrom, c.Path)
		c.Path = remote
		c.Trusted = true
	}
}

// steamCloudRemotes 找出每个 AppID 在 Steam userdata 里的 remote 目录。
// 同一款游戏有多个账号时，取文件修改时间最新的那一个。
func steamCloudRemotes(root string) map[string]string {
	out := map[string]string{}
	newest := map[string]time.Time{}
	accounts, _, ok := sub(filepath.Join(root, "userdata"))
	if !ok {
		return out
	}
	for _, acct := range accounts {
		acctDir := filepath.Join(root, "userdata", acct)
		apps, _, ok := sub(acctDir)
		if !ok {
			continue
		}
		for _, appid := range apps {
			remote := filepath.Join(acctDir, appid, "remote")
			if !isDir(remote) {
				continue
			}
			at := newestTime(remote)
			key := strings.ToLower(appid)
			if _, seen := out[key]; !seen || at.After(newest[key]) {
				out[key] = remote
				newest[key] = at
			}
		}
	}
	return out
}

// newestTime 返回目录里最新的文件修改时间；空目录返回零值。
func newestTime(dir string) time.Time {
	var newest time.Time
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	return newest
}
