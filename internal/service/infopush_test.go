package service

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CrazyStudent13/save-hub/internal/auth"
	"github.com/CrazyStudent13/save-hub/internal/config"
	"github.com/CrazyStudent13/save-hub/internal/steamstore"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

type pushCapture struct {
	auth        string
	path        string
	uploadAuth  string
	uploadPath  string
	uploadFile  string
	uploadType  string
	uploadData  []byte
	uploadCount int
	payload     struct {
		Games []auth.GameInfoPushItem `json:"games"`
	}
}

func setupPushFixture(t *testing.T, g store.Game, status int, reply string) (fixture, store.Game, *pushCapture) {
	t.Helper()
	return setupPushFixtureWithUpload(t, g, status, reply, http.StatusOK, `{"code":200,"msg":"ok","data":{"url":"/profile/game/icon/uploaded.png"}}`)
}

func stubCompleteSteamMeta(f fixture) {
	f.svc.steamMeta = func(ids []int) map[int]steamstore.Meta {
		out := make(map[int]steamstore.Meta, len(ids))
		for _, id := range ids {
			out[id] = testSteamMeta()
		}
		return out
	}
}

func testSteamMeta() steamstore.Meta {
	return steamstore.Meta{
		Cover:       "https://cdn.example/cover.jpg",
		ReleaseDate: "2020-01-01",
		Developer:   "Dev",
		Publisher:   "Pub",
		Genres:      "冒险",
		Languages:   "简体中文",
		Description: "A complete test description.",
	}
}

func setupPushFixtureWithUpload(t *testing.T, g store.Game, status int, reply string, uploadStatus int, uploadReply string) (fixture, store.Game, *pushCapture) {
	t.Helper()
	f := newFixture(t)
	if g.Path == "" {
		g.Path = f.newSaveDir("PushGame", "slot1")
	}
	if g.Source == "" {
		g.Source = store.SourceManual
	}
	if id, ok := parseSteamAppID(g.SteamAppID); ok && g.InstallDir == "" {
		g.InstallDir = filepath.Join(f.roots.Steam, "steamapps", "common", strconv.Itoa(id))
		if err := os.MkdirAll(g.InstallDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stubCompleteSteamMeta(f)
	added, err := f.svc.store.AddGame(g)
	if err != nil {
		t.Fatal(err)
	}
	capture := &pushCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"登录成功","data":{"token":"tok-push"}}`)
		case "/api/getInfo":
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"ok","user":{"userId":3,"userName":"alice","email":"a@b.co"},"roles":["user"],"permissions":[]}`)
		case "/api/common/upload":
			capture.uploadCount++
			capture.uploadAuth = r.Header.Get("Authorization")
			_ = r.ParseMultipartForm(1 << 20)
			capture.uploadPath = r.FormValue("path")
			if file, header, err := r.FormFile("file"); err == nil {
				capture.uploadFile = header.Filename
				capture.uploadType = header.Header.Get("Content-Type")
				capture.uploadData, _ = io.ReadAll(file)
				file.Close()
			}
			jsonReply(w, uploadStatus, uploadReply)
		case "/api/post/game/info/push":
			capture.auth = r.Header.Get("Authorization")
			capture.path = r.URL.Path
			data, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(data, &capture.payload); err != nil {
				t.Errorf("push request body: %v", err)
			}
			jsonReply(w, status, reply)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	if err := f.svc.SetAuthBaseURL(srv.URL); err != nil {
		t.Fatal(err)
	}
	login := f.svc.AuthLogin(AuthLoginInput{Username: "alice@example.com", Password: "secret"})
	if login.Error != nil || !login.State.SignedIn {
		t.Fatalf("login failed: %+v", login)
	}
	return f, added, capture
}

type batchPushCapture struct {
	auth    string
	chunks  [][]auth.GameInfoPushItem
	mu      sync.Mutex
	uploads []batchIconUpload
}

type batchIconUpload struct {
	auth     string
	path     string
	fileName string
	fileType string
	data     []byte
}

func setupBatchPushServer(t *testing.T, f fixture, handler func([]auth.GameInfoPushItem) []auth.GameInfoPushResult) *batchPushCapture {
	t.Helper()
	capture := &batchPushCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"登录成功","data":{"token":"tok-batch"}}`)
		case "/api/getInfo":
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"ok","user":{"userId":3,"userName":"alice","email":"a@b.co"},"roles":["user"],"permissions":[]}`)
		case "/api/common/upload":
			upload := batchIconUpload{auth: r.Header.Get("Authorization")}
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("parse multipart: %v", err)
				http.Error(w, "bad multipart", http.StatusBadRequest)
				return
			}
			upload.path = r.FormValue("path")
			file, header, err := r.FormFile("file")
			if err != nil {
				t.Errorf("form file: %v", err)
				http.Error(w, "missing file", http.StatusBadRequest)
				return
			}
			upload.fileName = header.Filename
			upload.fileType = header.Header.Get("Content-Type")
			upload.data, _ = io.ReadAll(file)
			file.Close()
			capture.mu.Lock()
			capture.uploads = append(capture.uploads, upload)
			capture.mu.Unlock()
			url := "/profile/game/icon/" + upload.fileName
			reply, _ := json.Marshal(map[string]any{
				"code": auth.CodeSuccess,
				"msg":  "操作成功",
				"data": map[string]string{"url": url},
			})
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(reply)
		case "/api/post/game/info/push":
			capture.auth = r.Header.Get("Authorization")
			var payload struct {
				Games []auth.GameInfoPushItem `json:"games"`
			}
			data, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(data, &payload); err != nil {
				t.Errorf("push request body: %v", err)
			}
			capture.chunks = append(capture.chunks, payload.Games)
			results := handler(payload.Games)
			summary := auth.GameInfoPushSummary{Total: len(results)}
			for _, res := range results {
				switch res.Status {
				case auth.GameInfoStatusMatched:
					summary.Matched++
				case auth.GameInfoStatusConflict:
					summary.Conflict++
				case auth.GameInfoStatusUnmatched:
					summary.Unmatched++
				case auth.GameInfoStatusCreated:
					summary.Created++
				}
				if res.Enriched {
					summary.Enriched++
				}
			}
			reply, _ := json.Marshal(map[string]any{
				"code": auth.CodeSuccess,
				"msg":  "操作成功",
				"data": auth.GameInfoPushResponse{Summary: summary, Results: results},
			})
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(reply)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	if err := f.svc.SetAuthBaseURL(srv.URL); err != nil {
		t.Fatal(err)
	}
	login := f.svc.AuthLogin(AuthLoginInput{Username: "alice@example.com", Password: "secret"})
	if login.Error != nil || !login.State.SignedIn {
		t.Fatalf("login failed: %+v", login)
	}
	return capture
}

func writeSteamManifestFile(t *testing.T, f fixture, appID, name string) {
	t.Helper()
	f.write(filepath.Join(f.roots.Steam, "steamapps", "appmanifest_"+appID+".acf"), `"AppState"
{
	"appid"		"`+appID+`"
	"name"		"`+name+`"
	"installdir"	"`+appID+`"
}
`)
}

// writeSteamManifest 写一份 Steam 清单，并在 steamapps/common 下建好安装目录。
func writeSteamManifest(t *testing.T, f fixture, appID, name string) {
	t.Helper()
	writeSteamManifestFile(t, f, appID, name)
	if err := os.MkdirAll(filepath.Join(f.roots.Steam, "steamapps", "common", appID), 0o755); err != nil {
		t.Fatal(err)
	}
}

// writeSteamManifestShell 只写清单、不建安装目录，模拟没装游戏的空壳条目。
func writeSteamManifestShell(t *testing.T, f fixture, appID, name string) {
	t.Helper()
	writeSteamManifestFile(t, f, appID, name)
}

func writeLocalIcon(t *testing.T, f fixture, gameID, content string) string {
	t.Helper()
	p := filepath.Join(f.svc.store.IconsDir(), gameID+".png")
	f.write(p, content)
	return p
}

func TestPushSteamLibraryInfoUploadsInstalledGames(t *testing.T) {
	f := newFixture(t)
	writeSteamManifest(t, f, "1876890", "Store Name")
	writeSteamManifest(t, f, "620", "Portal 2")
	writeSteamManifest(t, f, "1145360", "Hades")
	writeSteamManifest(t, f, "570", "Dota 2")
	writeSteamManifest(t, f, "1234567", strings.Repeat("长", 129))
	writeSteamManifest(t, f, "bad", "Bad ID")
	writeSteamManifest(t, f, "999", "Steam Linux Runtime 3.0 (sniper)")
	writeSteamManifest(t, f, "998", "Proton Experimental")
	stubCompleteSteamMeta(f)

	shard := []byte(makeLocalizedShard(1876890, map[string]string{
		"schinese": "示例游戏",
		"english":  "Sample Game",
	}))
	shardDir := filepath.Join(f.roots.Steam, "appcache", "appinfo")
	if err := os.MkdirAll(shardDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shardDir, "appinfo_6d.vdf"), shard, 0o644); err != nil {
		t.Fatal(err)
	}

	capture := setupBatchPushServer(t, f, func(items []auth.GameInfoPushItem) []auth.GameInfoPushResult {
		results := make([]auth.GameInfoPushResult, 0, len(items))
		for _, item := range items {
			switch item.SteamAppID {
			case 1876890:
				results = append(results, auth.GameInfoPushResult{
					SteamAppID: item.SteamAppID, Name: item.Name, Status: InfoPushMatched,
					GameID: 7, MatchedBy: "steamAppId", RemoteName: item.Name,
				})
			case 620:
				results = append(results, auth.GameInfoPushResult{
					SteamAppID: item.SteamAppID, Name: item.Name, Status: InfoPushConflict,
					GameID: 8, MatchedBy: "name", RemoteName: "Portal 2 (Remote)",
				})
			case 1145360:
				results = append(results, auth.GameInfoPushResult{
					SteamAppID: item.SteamAppID, Name: item.Name, Status: InfoPushCreated,
					GameID: 9, RemoteName: item.Name,
				})
			default:
				results = append(results, auth.GameInfoPushResult{
					SteamAppID: item.SteamAppID, Name: item.Name, Status: InfoPushUnmatched,
				})
			}
		}
		return results
	})

	res, err := f.svc.PushSteamLibraryInfo()
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 4 || res.Matched != 1 || res.Conflict != 1 || res.Created != 1 || res.Unmatched != 1 ||
		res.Skipped != 2 || res.SkippedNotInstalled != 0 || res.SkippedIncomplete != 0 {
		t.Errorf("result = %+v", res)
	}
	if capture.auth != "Bearer tok-batch" {
		t.Errorf("auth = %q", capture.auth)
	}
	if len(capture.chunks) != 1 || len(capture.chunks[0]) != 4 {
		t.Fatalf("chunks = %+v", capture.chunks)
	}
	items := capture.chunks[0]
	var sample, portal *auth.GameInfoPushItem
	for i := range items {
		switch items[i].SteamAppID {
		case 1876890:
			sample = &items[i]
		case 620:
			portal = &items[i]
		}
	}
	if sample == nil || portal == nil {
		t.Fatalf("items = %+v", items)
	}
	if sample.Name != "示例游戏" || sample.Source != "steam" {
		t.Errorf("sample item = %+v", sample)
	}
	if !slices.Contains(sample.Aliases, "Store Name") || !slices.Contains(sample.Aliases, "Sample Game") ||
		slices.Contains(sample.Aliases, "示例游戏") {
		t.Errorf("sample aliases = %v", sample.Aliases)
	}
	if portal.Name != "Portal 2" || portal.Source != "steam" || len(portal.Aliases) != 0 {
		t.Errorf("portal item = %+v", portal)
	}
}

func TestPushSteamLibraryInfoSplitsBatches(t *testing.T) {
	f := newFixture(t)
	total := infoPushBatchSize + 1
	for i := 0; i < total; i++ {
		writeSteamManifest(t, f, strconv.Itoa(300000+i), fmt.Sprintf("Batch Game %03d", i))
	}
	stubCompleteSteamMeta(f)
	capture := setupBatchPushServer(t, f, func(items []auth.GameInfoPushItem) []auth.GameInfoPushResult {
		results := make([]auth.GameInfoPushResult, 0, len(items))
		for _, item := range items {
			results = append(results, auth.GameInfoPushResult{
				SteamAppID: item.SteamAppID, Name: item.Name, Status: InfoPushUnmatched,
			})
		}
		return results
	})

	res, err := f.svc.PushSteamLibraryInfo()
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != total || res.Unmatched != total || res.Matched != 0 || res.Conflict != 0 || res.Skipped != 0 {
		t.Errorf("result = %+v", res)
	}
	if len(capture.chunks) != 2 {
		t.Fatalf("chunks = %d, want 2", len(capture.chunks))
	}
	if len(capture.chunks[0]) != infoPushBatchSize || len(capture.chunks[1]) != 1 {
		t.Fatalf("chunk sizes = %d/%d", len(capture.chunks[0]), len(capture.chunks[1]))
	}
}

func TestPushSteamLibraryInfoWithoutInstalledGames(t *testing.T) {
	f := newFixture(t)
	setupBatchPushServer(t, f, func(items []auth.GameInfoPushItem) []auth.GameInfoPushResult { return nil })
	_, err := f.svc.PushSteamLibraryInfo()
	if err == nil || !strings.Contains(err.Error(), "Steam") || !strings.Contains(err.Error(), "没有找到") {
		t.Fatalf("err = %v, want no installed Steam games", err)
	}
}

func TestPushSteamLibraryInfoRequiresLogin(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.PushSteamLibraryInfo()
	if err == nil || !strings.Contains(err.Error(), "请先登录") {
		t.Fatalf("err = %v, want login required", err)
	}
}

func TestPushGameInfoSavesResultAndOriginal(t *testing.T) {
	g := store.Game{
		Name: "ELDEN RING",
		LocalizedNames: map[string]string{
			"schinese": "艾尔登法环",
			"tchinese": "艾爾登法環",
			"english":  "ELDEN RING",
			"japanese": "エルデンリング",
		},
		InfoSources: map[string]string{store.InfoFieldName: store.InfoSourceSteam},
		SteamAppID:  "1245620",
	}
	reply := `{"code":200,"msg":"操作成功","data":{"summary":{"total":1,"conflict":1},"results":[{"steamAppId":1245620,"name":"艾尔登法环","status":"conflict","gameId":88,"matchedBy":"steamAppId","remoteName":"Elden Ring","remoteNames":["Elden Ring","ELDEN RING"]}]}}`
	f, game, cap := setupPushFixture(t, g, http.StatusOK, reply)

	res, err := f.svc.PushGameInfo(game.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cap.auth != "Bearer tok-push" || cap.path != "/api/post/game/info/push" {
		t.Errorf("auth = %q path = %q", cap.auth, cap.path)
	}
	if len(cap.payload.Games) != 1 {
		t.Fatalf("pushed games = %+v", cap.payload.Games)
	}
	item := cap.payload.Games[0]
	if item.Name != "艾尔登法环" || item.SteamAppID != 1245620 || item.Source != "steam" {
		t.Errorf("pushed item = %+v", item)
	}
	for _, want := range []string{"ELDEN RING", "艾爾登法環", "エルデンリング"} {
		if !slices.Contains(item.Aliases, want) {
			t.Errorf("aliases %v missing %q", item.Aliases, want)
		}
	}
	if slices.Contains(item.Aliases, "艾尔登法环") {
		t.Errorf("primary name should not repeat in aliases: %v", item.Aliases)
	}
	if res.Status != InfoPushConflict || res.RemoteGameID != 88 || res.MatchedBy != "steamAppId" || res.RemoteName != "Elden Ring" {
		t.Errorf("result = %+v", res)
	}

	stored, ok := findGameByID(f.svc.store.Library(), game.ID)
	if !ok || stored.InfoPush == nil {
		t.Fatalf("stored game missing infoPush: %+v ok=%v", stored.InfoPush, ok)
	}
	push := stored.InfoPush
	if push.Status != InfoPushConflict || push.RemoteGameID != 88 || push.MatchedBy != "steamAppId" ||
		push.RemoteName != "Elden Ring" || push.PushedAt.IsZero() {
		t.Errorf("stored infoPush = %+v", push)
	}
	orig := push.Original
	if orig.Name != "ELDEN RING" || orig.NameEdited || orig.SteamAppID != "1245620" ||
		orig.LocalizedNames["schinese"] != "艾尔登法环" || orig.InfoSources[store.InfoFieldName] != store.InfoSourceSteam {
		t.Errorf("original = %+v", orig)
	}

	views, err := f.svc.ListGames()
	if err != nil {
		t.Fatal(err)
	}
	var view *GameView
	for i := range views {
		if views[i].ID == game.ID {
			view = &views[i]
		}
	}
	if view == nil || view.InfoPush == nil {
		t.Fatalf("view missing infoPush: %+v", view)
	}
	if view.InfoPush.Status != InfoPushConflict || view.InfoPush.RemoteName != "Elden Ring" ||
		view.InfoPush.RemoteGameID != 88 || view.InfoPush.Time == "" {
		t.Errorf("view infoPush = %+v", view.InfoPush)
	}
	if _, err := time.ParseInLocation(TimeLayout, view.InfoPush.Time, time.Local); err != nil {
		t.Errorf("view time %q: %v", view.InfoPush.Time, err)
	}
}

func TestPushGameInfoStatuses(t *testing.T) {
	cases := []struct {
		name       string
		reply      string
		wantStatus string
		wantID     int
		wantRemote string
	}{
		{
			name:       "matched",
			reply:      `{"code":200,"msg":"ok","data":{"summary":{"total":1,"matched":1},"results":[{"name":"中文名","status":"matched","gameId":7,"matchedBy":"name","remoteName":"中文名"}]}}`,
			wantStatus: InfoPushMatched,
			wantID:     7,
			wantRemote: "中文名",
		},
		{
			name:       "created",
			reply:      `{"code":200,"msg":"ok","data":{"summary":{"total":1,"created":1},"results":[{"steamAppId":999,"name":"中文名","status":"created","gameId":46,"remoteName":"中文名"}]}}`,
			wantStatus: InfoPushCreated,
			wantID:     46,
			wantRemote: "中文名",
		},
		{
			name:       "unmatched",
			reply:      `{"code":200,"msg":"ok","data":{"summary":{"total":1,"unmatched":1},"results":[{"name":"中文名","status":"unmatched"}]}}`,
			wantStatus: InfoPushUnmatched,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, game, _ := setupPushFixture(t, store.Game{
				Name:           "RAW NAME",
				LocalizedNames: map[string]string{"schinese": "中文名"},
				SteamAppID:     "570",
			}, http.StatusOK, tc.reply)
			res, err := f.svc.PushGameInfo(game.ID)
			if err != nil {
				t.Fatal(err)
			}
			if res.Status != tc.wantStatus || res.RemoteGameID != tc.wantID || res.RemoteName != tc.wantRemote {
				t.Errorf("result = %+v", res)
			}
			stored, _ := findGameByID(f.svc.store.Library(), game.ID)
			if stored.InfoPush == nil || stored.InfoPush.Status != tc.wantStatus {
				t.Errorf("stored infoPush = %+v", stored.InfoPush)
			}
			if stored.InfoPush != nil && stored.InfoPush.Original.Name != "RAW NAME" {
				t.Errorf("original name = %q", stored.InfoPush.Original.Name)
			}
		})
	}
}

func TestPushGameInfoRequiresLogin(t *testing.T) {
	f := newFixture(t)
	g, err := f.svc.store.AddGame(store.Game{
		Name:   "Some Game",
		Path:   f.newSaveDir("SomeGame", "save"),
		Source: store.SourceManual,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.PushGameInfo(g.ID)
	if err == nil || !strings.Contains(err.Error(), "请先登录") {
		t.Fatalf("err = %v, want login required", err)
	}
}

func TestPushGameInfoUnauthorizedClearsSession(t *testing.T) {
	f, game, _ := setupPushFixture(t, store.Game{Name: "Dota 2", SteamAppID: "570"}, http.StatusUnauthorized,
		`{"code":401,"msg":"登录已过期，请重新登录"}`)
	if !f.svc.GetAuthState().SignedIn {
		t.Fatal("fixture should be logged in")
	}
	_, err := f.svc.PushGameInfo(game.ID)
	if err == nil || !strings.Contains(err.Error(), "登录已过期") {
		t.Fatalf("err = %v, want unauthorized message", err)
	}
	if state := f.svc.GetAuthState(); state.SignedIn || state.User != nil {
		t.Errorf("state after 401 = %+v", state)
	}
	cfg, err := config.Load(f.env.SettingsPath)
	if err != nil || cfg.Auth.Token != "" {
		t.Errorf("saved auth after 401 = %+v err = %v", cfg.Auth, err)
	}
	stored, ok := findGameByID(f.svc.store.Library(), game.ID)
	if !ok || stored.InfoPush != nil {
		t.Errorf("401 should not persist a push result: %+v", stored.InfoPush)
	}
}

func TestPushGameInfoIncludesSteamMetadata(t *testing.T) {
	g := store.Game{
		Name:           "Bunny eShop",
		LocalizedNames: map[string]string{"schinese": "小白兔电商"},
		InfoSources:    map[string]string{store.InfoFieldName: store.InfoSourceSteam},
		SteamAppID:     "1111460",
	}
	reply := `{"code":200,"msg":"ok","data":{"summary":{"total":1,"matched":1,"enriched":1},"results":[{"steamAppId":1111460,"name":"小白兔电商","status":"matched","enriched":true,"gameId":4,"matchedBy":"steamAppId","remoteName":"小白兔电商"}]}}`
	f, game, capture := setupPushFixture(t, g, http.StatusOK, reply)
	var gotIDs []int
	f.svc.steamMeta = func(ids []int) map[int]steamstore.Meta {
		gotIDs = append([]int(nil), ids...)
		return map[int]steamstore.Meta{
			1111460: {
				Cover:       "https://cdn.example/1111460.jpg",
				ReleaseDate: "2021-11-11",
				Developer:   "落叶岛项目组",
				Publisher:   "NVLMaker",
				Genres:      "冒险,模拟经营",
				Languages:   "简体中文,英语",
				Description: "简介",
			},
		}
	}

	res, err := f.svc.PushGameInfo(game.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gotIDs, []int{1111460}) {
		t.Errorf("metadata requested for %v, want [1111460]", gotIDs)
	}
	if len(capture.payload.Games) != 1 {
		t.Fatalf("pushed games = %+v", capture.payload.Games)
	}
	item := capture.payload.Games[0]
	if item.Cover != "https://cdn.example/1111460.jpg" || item.ReleaseDate != "2021-11-11" ||
		item.Developer != "落叶岛项目组" || item.Publisher != "NVLMaker" ||
		item.Genres != "冒险,模拟经营" || item.Languages != "简体中文,英语" || item.Description != "简介" {
		t.Errorf("pushed item = %+v", item)
	}
	if !res.Enriched {
		t.Errorf("result should be enriched: %+v", res)
	}
}

func TestPushGameInfoRejectsNonSteamGame(t *testing.T) {
	reply := `{"code":200,"msg":"ok","data":{"summary":{"total":1,"unmatched":1},"results":[{"name":"Manual Name","status":"unmatched"}]}}`
	f, game, capture := setupPushFixture(t, store.Game{
		Name:        "Manual Game",
		InfoSources: map[string]string{store.InfoFieldName: store.InfoSourceManual},
	}, http.StatusOK, reply)

	_, err := f.svc.PushGameInfo(game.ID)
	if err == nil || !strings.Contains(err.Error(), "只支持同步 Steam 游戏") {
		t.Fatalf("err = %v, want non-Steam rejected", err)
	}
	if len(capture.payload.Games) != 0 {
		t.Errorf("non-Steam game should not be pushed: %+v", capture.payload.Games)
	}
}

func TestPushGameInfoEnrichesRenamedSteamGame(t *testing.T) {
	reply := `{"code":200,"msg":"ok","data":{"summary":{"total":1,"unmatched":1},"results":[{"steamAppId":570,"name":"我的 Dota","status":"unmatched"}]}}`
	f, game, capture := setupPushFixture(t, store.Game{
		Name:        "我的 Dota",
		NameEdited:  true,
		InfoSources: map[string]string{store.InfoFieldName: store.InfoSourceManual},
		SteamAppID:  "570",
	}, http.StatusOK, reply)
	calls := 0
	f.svc.steamMeta = func(ids []int) map[int]steamstore.Meta {
		calls++
		meta := testSteamMeta()
		meta.Description = "一段中文简介。"
		return map[int]steamstore.Meta{570: meta}
	}

	if _, err := f.svc.PushGameInfo(game.ID); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Errorf("steam metadata calls = %d, want 1", calls)
	}
	if len(capture.payload.Games) != 1 {
		t.Fatalf("pushed games = %+v", capture.payload.Games)
	}
	item := capture.payload.Games[0]
	if item.Name != "我的 Dota" || item.Source != store.InfoSourceManual || item.Cover == "" || item.Description == "" {
		t.Errorf("pushed renamed steam item = %+v", item)
	}
}

func TestPushSteamLibraryInfoIncludesSteamMetadata(t *testing.T) {
	f := newFixture(t)
	writeSteamManifest(t, f, "570", "Dota 2")
	writeSteamManifest(t, f, "620", "Portal 2")
	var gotIDs []int
	f.svc.steamMeta = func(ids []int) map[int]steamstore.Meta {
		gotIDs = append([]int(nil), ids...)
		return map[int]steamstore.Meta{
			570: {
				Cover:       "https://cdn.example/570.jpg",
				ReleaseDate: "2013-07-09",
				Developer:   "Valve",
				Publisher:   "Valve",
				Genres:      "动作,策略",
				Languages:   "简体中文,英语",
				Description: "A description for Dota 2.",
			},
			620: {
				Cover:       "https://cdn.example/620.jpg",
				ReleaseDate: "2011-04-19",
				Developer:   "Valve",
				Publisher:   "Valve",
				Genres:      "解谜",
				Languages:   "简体中文,英语",
				Description: "A description for Portal 2.",
			},
		}
	}
	capture := setupBatchPushServer(t, f, func(items []auth.GameInfoPushItem) []auth.GameInfoPushResult {
		results := make([]auth.GameInfoPushResult, 0, len(items))
		for _, item := range items {
			if item.SteamAppID == 570 {
				results = append(results, auth.GameInfoPushResult{
					SteamAppID: item.SteamAppID, Name: item.Name, Status: InfoPushMatched, Enriched: true,
					GameID: 7, MatchedBy: "steamAppId", RemoteName: item.Name,
				})
				continue
			}
			results = append(results, auth.GameInfoPushResult{
				SteamAppID: item.SteamAppID, Name: item.Name, Status: InfoPushUnmatched,
			})
		}
		return results
	})

	res, err := f.svc.PushSteamLibraryInfo()
	if err != nil {
		t.Fatal(err)
	}
	if len(gotIDs) != 2 || !slices.Contains(gotIDs, 570) || !slices.Contains(gotIDs, 620) {
		t.Errorf("metadata requested for %v, want [570 620]", gotIDs)
	}
	if res.Total != 2 || res.Matched != 1 || res.Unmatched != 1 || res.Enriched != 1 {
		t.Errorf("result = %+v", res)
	}
	if len(capture.chunks) != 1 || len(capture.chunks[0]) != 2 {
		t.Fatalf("chunks = %+v", capture.chunks)
	}
	var dota, portal *auth.GameInfoPushItem
	for i := range capture.chunks[0] {
		switch capture.chunks[0][i].SteamAppID {
		case 570:
			dota = &capture.chunks[0][i]
		case 620:
			portal = &capture.chunks[0][i]
		}
	}
	if dota == nil || portal == nil {
		t.Fatalf("items = %+v", capture.chunks[0])
	}
	if dota.Cover != "https://cdn.example/570.jpg" || dota.ReleaseDate != "2013-07-09" ||
		dota.Developer != "Valve" || dota.Publisher != "Valve" ||
		dota.Genres != "动作,策略" || dota.Languages != "简体中文,英语" || dota.Description != "A description for Dota 2." {
		t.Errorf("dota item = %+v", dota)
	}
	if portal.Cover != "https://cdn.example/620.jpg" || portal.Description != "A description for Portal 2." {
		t.Errorf("portal item = %+v", portal)
	}
}

func TestPushGameInfoUploadsLocalIcon(t *testing.T) {
	reply := `{"code":200,"msg":"ok","data":{"summary":{"total":1,"matched":1,"enriched":1},"results":[{"steamAppId":570,"name":"Dota 2","status":"matched","enriched":true,"gameId":7,"matchedBy":"steamAppId","remoteName":"Dota 2"}]}}`
	f, game, capture := setupPushFixture(t, store.Game{Name: "Dota 2", SteamAppID: "570"}, http.StatusOK, reply)
	writeLocalIcon(t, f, game.ID, "local-icon-bytes")

	res, err := f.svc.PushGameInfo(game.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Enriched {
		t.Errorf("result should be enriched: %+v", res)
	}
	if capture.uploadCount != 1 || capture.uploadAuth != "Bearer tok-push" ||
		capture.uploadPath != "game/icon" || capture.uploadFile != game.ID+".png" ||
		capture.uploadType != "image/png" || string(capture.uploadData) != "local-icon-bytes" {
		t.Errorf("upload = count %d auth %q path %q file %q type %q data %q",
			capture.uploadCount, capture.uploadAuth, capture.uploadPath, capture.uploadFile, capture.uploadType, capture.uploadData)
	}
	if len(capture.payload.Games) != 1 || capture.payload.Games[0].Icon != "/profile/game/icon/uploaded.png" {
		t.Errorf("pushed games = %+v", capture.payload.Games)
	}
}

func TestPushGameInfoIconUploadFailureDoesNotBlockPush(t *testing.T) {
	reply := `{"code":200,"msg":"ok","data":{"summary":{"total":1,"matched":1},"results":[{"name":"Other Game","status":"matched","gameId":8,"matchedBy":"name","remoteName":"Other Game"}]}}`
	f, game, capture := setupPushFixtureWithUpload(t, store.Game{Name: "Other Game", SteamAppID: "570"},
		http.StatusOK, reply, http.StatusInternalServerError, `{"code":500,"msg":"上传失败"}`)
	writeLocalIcon(t, f, game.ID, "local-icon-bytes")

	res, err := f.svc.PushGameInfo(game.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != InfoPushMatched {
		t.Errorf("result = %+v", res)
	}
	if capture.uploadCount != 1 {
		t.Errorf("upload count = %d, want 1 attempt", capture.uploadCount)
	}
	if len(capture.payload.Games) != 1 || capture.payload.Games[0].Icon != "" {
		t.Errorf("pushed games = %+v", capture.payload.Games)
	}
}

func TestPushSteamLibraryInfoUploadsLocalIcons(t *testing.T) {
	f := newFixture(t)
	writeSteamManifest(t, f, "570", "Dota 2")
	writeSteamManifest(t, f, "620", "Portal 2")
	writeSteamManifest(t, f, "1145360", "Hades")
	stubCompleteSteamMeta(f)
	g, err := f.svc.store.AddGame(store.Game{
		Name:       "Dota 2",
		SteamAppID: "570",
		Path:       f.newSaveDir("Dota2", "save"),
		Source:     store.SourceAuto,
	})
	if err != nil {
		t.Fatal(err)
	}
	writeLocalIcon(t, f, g.ID, "library-icon")
	f.write(filepath.Join(f.roots.Steam, "appcache", "librarycache", "620_icon.jpg"), "steam-icon")

	capture := setupBatchPushServer(t, f, func(items []auth.GameInfoPushItem) []auth.GameInfoPushResult {
		results := make([]auth.GameInfoPushResult, 0, len(items))
		for _, item := range items {
			results = append(results, auth.GameInfoPushResult{
				SteamAppID: item.SteamAppID, Name: item.Name, Status: InfoPushMatched,
				GameID: item.SteamAppID, MatchedBy: "steamAppId", RemoteName: item.Name,
			})
		}
		return results
	})

	res, err := f.svc.PushSteamLibraryInfo()
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 3 || res.Matched != 3 {
		t.Errorf("result = %+v", res)
	}
	if len(capture.chunks) != 1 || len(capture.chunks[0]) != 3 {
		t.Fatalf("chunks = %+v", capture.chunks)
	}
	byAppID := map[int]auth.GameInfoPushItem{}
	for _, item := range capture.chunks[0] {
		byAppID[item.SteamAppID] = item
	}
	if got := byAppID[570].Icon; got != "/profile/game/icon/"+g.ID+".png" {
		t.Errorf("570 icon = %q", got)
	}
	if got := byAppID[620].Icon; got != "/profile/game/icon/620_icon.jpg" {
		t.Errorf("620 icon = %q", got)
	}
	if got := byAppID[1145360].Icon; got != "" {
		t.Errorf("1145360 icon = %q, want empty", got)
	}
	if len(capture.uploads) != 2 {
		t.Fatalf("uploads = %+v", capture.uploads)
	}
	for _, up := range capture.uploads {
		if up.auth != "Bearer tok-batch" || up.path != "game/icon" {
			t.Errorf("upload = %+v", up)
		}
		switch up.fileName {
		case g.ID + ".png":
			if up.fileType != "image/png" || string(up.data) != "library-icon" {
				t.Errorf("library upload = %+v", up)
			}
		case "620_icon.jpg":
			if up.fileType != "image/jpeg" || string(up.data) != "steam-icon" {
				t.Errorf("steam upload = %+v", up)
			}
		default:
			t.Errorf("unexpected upload = %+v", up)
		}
	}
}

func TestPushGameInfoRejectsNotInstalledGame(t *testing.T) {
	reply := `{"code":200,"msg":"ok","data":{"summary":{"total":1,"unmatched":1},"results":[{"steamAppId":570,"name":"Dota 2","status":"unmatched"}]}}`
	f, game, capture := setupPushFixture(t, store.Game{
		Name:       "Dota 2",
		SteamAppID: "570",
		InstallDir: filepath.Join(t.TempDir(), "missing"),
	}, http.StatusOK, reply)

	_, err := f.svc.PushGameInfo(game.ID)
	if err == nil || !strings.Contains(err.Error(), "没有安装在本机") {
		t.Fatalf("err = %v, want not installed rejected", err)
	}
	if len(capture.payload.Games) != 0 {
		t.Errorf("uninstalled game should not be pushed: %+v", capture.payload.Games)
	}
}

func TestPushGameInfoRejectsIncompleteInfo(t *testing.T) {
	reply := `{"code":200,"msg":"ok","data":{"summary":{"total":1,"unmatched":1},"results":[{"steamAppId":570,"name":"Dota 2","status":"unmatched"}]}}`
	f, game, capture := setupPushFixture(t, store.Game{Name: "Dota 2", SteamAppID: "570"}, http.StatusOK, reply)
	f.svc.steamMeta = func(ids []int) map[int]steamstore.Meta {
		meta := testSteamMeta()
		meta.Description = ""
		return map[int]steamstore.Meta{570: meta}
	}

	_, err := f.svc.PushGameInfo(game.ID)
	if err == nil || !strings.Contains(err.Error(), "资料不完整") || !strings.Contains(err.Error(), "缺少游戏简介") {
		t.Fatalf("err = %v, want incomplete rejected", err)
	}
	if len(capture.payload.Games) != 0 {
		t.Errorf("incomplete game should not be pushed: %+v", capture.payload.Games)
	}
}

func TestPushRulesDisableSteamSource(t *testing.T) {
	reply := `{"code":200,"msg":"ok","data":{"summary":{"total":1,"unmatched":1},"results":[{"steamAppId":570,"name":"Dota 2","status":"unmatched"}]}}`
	f, game, capture := setupPushFixture(t, store.Game{Name: "Dota 2", SteamAppID: "570"}, http.StatusOK, reply)
	if err := f.svc.SetUploadRules([]string{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PushGameInfo(game.ID); err == nil || !strings.Contains(err.Error(), "同步规则未允许") {
		t.Fatalf("single push err = %v, want source disabled", err)
	}
	if len(capture.payload.Games) != 0 {
		t.Errorf("disabled source should not push: %+v", capture.payload.Games)
	}

	f2 := newFixture(t)
	writeSteamManifest(t, f2, "570", "Dota 2")
	stubCompleteSteamMeta(f2)
	setupBatchPushServer(t, f2, func(items []auth.GameInfoPushItem) []auth.GameInfoPushResult {
		t.Fatal("batch push should not be called when Steam source is disabled")
		return nil
	})
	if err := f2.svc.SetUploadRules([]string{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f2.svc.PushSteamLibraryInfo(); err == nil || !strings.Contains(err.Error(), "同步规则未允许") {
		t.Fatalf("batch push err = %v, want source disabled", err)
	}
}

func TestSetUploadRules(t *testing.T) {
	f := newFixture(t)
	if got := f.svc.GetSettings().UploadSources; !slices.Equal(got, []string{"steam"}) {
		t.Fatalf("default upload sources = %v, want [steam]", got)
	}
	if err := f.svc.SetUploadRules([]string{"epic"}); err == nil || !strings.Contains(err.Error(), "未知的同步来源") {
		t.Fatalf("err = %v, want unknown source rejected", err)
	}
	if err := f.svc.SetUploadRules([]string{"steam", "steam"}); err != nil {
		t.Fatal(err)
	}
	if got := f.svc.GetSettings().UploadSources; !slices.Equal(got, []string{"steam"}) {
		t.Errorf("deduped upload sources = %v", got)
	}
	if err := f.svc.SetUploadRules([]string{}); err != nil {
		t.Fatal(err)
	}
	if got := f.svc.GetSettings().UploadSources; len(got) != 0 {
		t.Errorf("upload sources after clearing = %v, want empty", got)
	}
	cfg, err := config.Load(f.env.SettingsPath)
	if err != nil {
		t.Fatal(err)
	}
	// 全部关掉要和「没配置过」区分开：落盘成空数组，重新读出来也不能默认放行 Steam。
	if cfg.Upload.Sources == nil || len(cfg.Upload.Sources) != 0 {
		t.Fatalf("saved upload sources = %#v, want non-nil empty", cfg.Upload.Sources)
	}
	if got := cfg.Upload.EffectiveSources(); len(got) != 0 {
		t.Errorf("effective sources after reload = %v, want empty", got)
	}
}

func TestGameViewUploadRules(t *testing.T) {
	f := newFixture(t)
	steamDir := filepath.Join(f.roots.Steam, "steamapps", "common", "570")
	if err := os.MkdirAll(steamDir, 0o755); err != nil {
		t.Fatal(err)
	}
	steamGame, err := f.svc.store.AddGame(store.Game{
		Name: "Dota 2", SteamAppID: "570", InstallDir: steamDir,
		Path: f.newSaveDir("Dota2", "x"), Source: store.SourceAuto,
	})
	if err != nil {
		t.Fatal(err)
	}
	nonSteam, err := f.svc.store.AddGame(store.Game{
		Name: "Manual Game", Path: f.newSaveDir("Manual", "x"), Source: store.SourceManual,
	})
	if err != nil {
		t.Fatal(err)
	}
	missing, err := f.svc.store.AddGame(store.Game{
		Name: "Gone", SteamAppID: "620", InstallDir: filepath.Join(t.TempDir(), "missing"),
		Path: f.newSaveDir("Gone", "x"), Source: store.SourceAuto,
	})
	if err != nil {
		t.Fatal(err)
	}
	listViews := func() map[string]GameView {
		t.Helper()
		views, err := f.svc.ListGames()
		if err != nil {
			t.Fatal(err)
		}
		out := make(map[string]GameView, len(views))
		for _, v := range views {
			out[v.ID] = v
		}
		return out
	}

	views := listViews()
	if v := views[steamGame.ID]; !v.Uploadable || v.UploadBlockReason != "" {
		t.Errorf("installed steam game uploadable = %v, reason = %q", v.Uploadable, v.UploadBlockReason)
	}
	if v := views[nonSteam.ID]; v.Uploadable || !strings.Contains(v.UploadBlockReason, "只支持同步 Steam 游戏") {
		t.Errorf("non-steam game uploadable = %v, reason = %q", v.Uploadable, v.UploadBlockReason)
	}
	if v := views[missing.ID]; v.Uploadable || !strings.Contains(v.UploadBlockReason, "没有安装在本机") {
		t.Errorf("uninstalled game uploadable = %v, reason = %q", v.Uploadable, v.UploadBlockReason)
	}
	if err := f.svc.SetUploadRules([]string{}); err != nil {
		t.Fatal(err)
	}
	views = listViews()
	if v := views[steamGame.ID]; v.Uploadable || !strings.Contains(v.UploadBlockReason, "同步规则未允许") {
		t.Errorf("disabled steam game uploadable = %v, reason = %q", v.Uploadable, v.UploadBlockReason)
	}
}

func TestPushSteamLibraryInfoSkipsShellAndIncomplete(t *testing.T) {
	f := newFixture(t)
	writeSteamManifestShell(t, f, "620", "Portal 2")
	writeSteamManifest(t, f, "570", "Dota 2")
	writeSteamManifest(t, f, "1145360", "Hades")
	f.svc.steamMeta = func(ids []int) map[int]steamstore.Meta {
		out := make(map[int]steamstore.Meta, len(ids))
		for _, id := range ids {
			switch id {
			case 570:
				out[id] = testSteamMeta()
			case 1145360:
				out[id] = steamstore.Meta{Cover: "https://cdn.example/1145360.jpg", Description: "A description."}
			}
		}
		return out
	}
	capture := setupBatchPushServer(t, f, func(items []auth.GameInfoPushItem) []auth.GameInfoPushResult {
		results := make([]auth.GameInfoPushResult, 0, len(items))
		for _, item := range items {
			results = append(results, auth.GameInfoPushResult{
				SteamAppID: item.SteamAppID, Name: item.Name, Status: InfoPushUnmatched,
			})
		}
		return results
	})

	res, err := f.svc.PushSteamLibraryInfo()
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || res.Unmatched != 1 || res.Skipped != 2 || res.SkippedNotInstalled != 1 || res.SkippedIncomplete != 1 {
		t.Errorf("result = %+v", res)
	}
	if len(capture.chunks) != 1 || len(capture.chunks[0]) != 1 || capture.chunks[0][0].SteamAppID != 570 {
		t.Errorf("chunks = %+v", capture.chunks)
	}
}

func TestPushSteamLibraryInfoPersistsInfoPush(t *testing.T) {
	f := newFixture(t)
	writeSteamManifest(t, f, "570", "Dota 2")
	stubCompleteSteamMeta(f)
	g, err := f.svc.store.AddGame(store.Game{
		Name:           "Dota 2",
		LocalizedNames: map[string]string{"schinese": "刀塔 2"},
		InfoSources:    map[string]string{store.InfoFieldName: store.InfoSourceSteam},
		SteamAppID:     "570",
		Path:           f.newSaveDir("Dota2", "save"),
		Source:         store.SourceAuto,
	})
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.svc.store.AddGame(store.Game{
		Name: "Other", Path: f.newSaveDir("Other", "save"), Source: store.SourceManual,
	})
	if err != nil {
		t.Fatal(err)
	}
	setupBatchPushServer(t, f, func(items []auth.GameInfoPushItem) []auth.GameInfoPushResult {
		results := make([]auth.GameInfoPushResult, 0, len(items))
		for _, item := range items {
			results = append(results, auth.GameInfoPushResult{
				SteamAppID: item.SteamAppID, Name: item.Name, Status: InfoPushMatched,
				GameID: 7, MatchedBy: "steamAppId", RemoteName: item.Name,
			})
		}
		return results
	})

	res, err := f.svc.PushSteamLibraryInfo()
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || res.Matched != 1 {
		t.Errorf("result = %+v", res)
	}
	stored, ok := findGameByID(f.svc.store.Library(), g.ID)
	if !ok || stored.InfoPush == nil {
		t.Fatalf("bulk push should save infoPush: %+v ok=%v", stored.InfoPush, ok)
	}
	push := stored.InfoPush
	if push.Status != InfoPushMatched || push.RemoteGameID != 7 || push.MatchedBy != "steamAppId" ||
		push.RemoteName != "Dota 2" || push.PushedAt.IsZero() {
		t.Errorf("stored infoPush = %+v", push)
	}
	if push.Original.Name != "Dota 2" || push.Original.SteamAppID != "570" || push.Original.LocalizedNames["schinese"] != "刀塔 2" {
		t.Errorf("original = %+v", push.Original)
	}
	storedOther, ok := findGameByID(f.svc.store.Library(), other.ID)
	if !ok || storedOther.InfoPush != nil {
		t.Errorf("unrelated game should not get infoPush: %+v", storedOther.InfoPush)
	}
	views, err := f.svc.ListGames()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, v := range views {
		if v.ID == g.ID {
			found = true
			if v.InfoPush == nil || v.InfoPush.Status != InfoPushMatched || v.InfoPush.Time == "" {
				t.Errorf("view infoPush = %+v", v.InfoPush)
			}
		}
	}
	if !found {
		t.Fatal("pushed game missing from ListGames")
	}
}

func TestInfoPushIncompleteReason(t *testing.T) {
	complete := auth.GameInfoPushItem{
		Name:        "Dota 2",
		Aliases:     []string{"刀塔 2"},
		Cover:       "https://cdn.example/cover.jpg",
		ReleaseDate: "2013-07-09",
		Developer:   "Valve",
		Publisher:   "Valve",
		Genres:      "动作",
		Languages:   "简体中文",
		Description: "这是中文简介。",
	}
	if got := infoPushIncompleteReason(complete); got != "" {
		t.Fatalf("complete item rejected: %s", got)
	}

	cases := []struct {
		name   string
		modify func(*auth.GameInfoPushItem)
		want   string
	}{
		{"missing description", func(it *auth.GameInfoPushItem) { it.Description = "" }, "缺少游戏简介"},
		{"no title in description language", func(it *auth.GameInfoPushItem) { it.Aliases = nil }, "缺少与简介同语言的标题"},
		{"chinese title with english description", func(it *auth.GameInfoPushItem) {
			it.Name, it.Aliases, it.Description = "刀塔 2", nil, "A description."
		}, "缺少与简介同语言的标题"},
		{"punctuation description", func(it *auth.GameInfoPushItem) { it.Description = "..." }, "缺少与简介同语言的标题"},
		{"too few base fields", func(it *auth.GameInfoPushItem) {
			it.Cover, it.ReleaseDate, it.Developer, it.Publisher, it.Genres, it.Languages = "cover", "2013-07-09", "Dev", "", "", ""
		}, "基础资料只有 3 项"},
		{"japanese set", func(it *auth.GameInfoPushItem) {
			it.Name, it.Aliases, it.Description = "ゲーム", nil, "これはゲームの説明です。"
		}, ""},
		{"korean set", func(it *auth.GameInfoPushItem) {
			it.Name, it.Aliases, it.Description = "게임", nil, "이것은 게임 설명입니다."
		}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item := complete
			tc.modify(&item)
			got := infoPushIncompleteReason(item)
			if tc.want == "" {
				if got != "" {
					t.Fatalf("reason = %q, want empty", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("reason = %q, want contains %q", got, tc.want)
			}
		})
	}
}

func TestBuildInfoPushItem(t *testing.T) {
	edited := store.Game{
		Name:           "我的名字",
		NameEdited:     true,
		LocalizedNames: map[string]string{"schinese": "中文原版", "english": "English Name"},
		SteamAppID:     "not-a-number",
	}
	item, err := buildInfoPushItem(edited)
	if err != nil {
		t.Fatal(err)
	}
	if item.Name != "我的名字" || item.SteamAppID != 0 || item.Source != store.InfoSourceManual {
		t.Errorf("edited item = %+v", item)
	}
	if slices.Contains(item.Aliases, "我的名字") || !slices.Contains(item.Aliases, "中文原版") || !slices.Contains(item.Aliases, "English Name") {
		t.Errorf("edited aliases = %v", item.Aliases)
	}

	raw := store.Game{
		Name:           "RAW",
		LocalizedNames: map[string]string{"schinese": "中文", "tchinese": "中文"},
		InfoSources:    map[string]string{store.InfoFieldName: store.InfoSourceSteam},
	}
	item, err = buildInfoPushItem(raw)
	if err != nil {
		t.Fatal(err)
	}
	if item.Name != "中文" || item.Source != "steam" || !slices.Equal(item.Aliases, []string{"RAW"}) {
		t.Errorf("raw item = %+v", item)
	}

	if _, err := buildInfoPushItem(store.Game{Name: "   "}); err == nil {
		t.Fatal("empty name should be rejected")
	}
}
