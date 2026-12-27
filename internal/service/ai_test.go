package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/config"
)

func TestSnapshotSavesGroupsAndAIReadsIt(t *testing.T) {
	f := newFixture(t)
	save := filepath.Join(f.home, "saves", "Knight")
	f.write(filepath.Join(save, "0.sav"), `{"progress":5,"stages":[1,2,3]}`)
	f.write(filepath.Join(save, "1.sav"), `{"progress":9,"days":12}`)
	f.write(filepath.Join(save, "JHSaveConfig.sav"), `{"volume":3}`)
	f.write(filepath.Join(save, "Config", "Engine.ini"), "[Core]\nA=1\n")
	f.write(filepath.Join(save, "Logs", "game.log"), "log line\n")
	g := f.add(save)
	back, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}

	layout, err := f.svc.SnapshotSaves(g.ID, back.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	if len(layout.Slots) != 2 || len(layout.Other) != 3 {
		t.Fatalf("slots=%v other=%v, want 2 slots and 3 other files", layout.Slots, layout.Other)
	}
	if layout.Slots[0].Label != "存档 0" || layout.Slots[1].Label != "存档 1" {
		t.Errorf("labels = %q, %q", layout.Slots[0].Label, layout.Slots[1].Label)
	}
	if layout.Slots[0].Analysis != nil {
		t.Errorf("fresh snapshot should have no analysis")
	}

	var calls atomic.Int32
	var userPrompt string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("authorization = %q", got)
		}
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("bad request body: %v", err)
		}
		if body.Model != "test-model" || len(body.Messages) != 2 {
			t.Errorf("model/messages = %q %d", body.Model, len(body.Messages))
		}
		for _, m := range body.Messages {
			if m.Role == "user" {
				userPrompt = m.Content
			}
		}
		w.Header().Set("Content-Type", "application/json")
		// 模拟有的模型爱套 markdown 代码块。
		content := "```json\n{\"title\":\"第 5 关 · 进度 5\",\"summary\":\"主线到第 5 关，第 12 天。\",\"items\":[{\"label\":\"进度\",\"value\":\"5\",\"source\":\"0.sav: progress\"},{\"label\":\"天数\",\"value\":\"12\",\"source\":\"1.sav: days\"}],\"confidence\":\"HIGH\",\"notes\":\"依据字段值\"}\n```"
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": content}}},
		})
	}))
	defer server.Close()

	if err := f.svc.SetAISettings(server.URL+"/v1", "test-key", "test-model"); err != nil {
		t.Fatal(err)
	}
	progress, err := f.svc.AnalyzeSlot(g.ID, back.SnapshotID, layout.Slots[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	if progress.Title != "第 5 关 · 进度 5" || progress.Confidence != "high" || progress.Model != "test-model" || len(progress.Items) != 2 {
		t.Errorf("progress = %+v", progress)
	}
	if calls.Load() != 1 {
		t.Errorf("AI calls = %d, want 1", calls.Load())
	}
	if !strings.Contains(userPrompt, "0.sav") || !strings.Contains(userPrompt, "progress") || !strings.Contains(userPrompt, "Knight") {
		t.Errorf("user prompt missing save content:\n%s", userPrompt)
	}
	if strings.Contains(userPrompt, "volume") {
		t.Errorf("user prompt should only include this slot's files, not JHSaveConfig.sav:\n%s", userPrompt)
	}

	// 解读结果缓存到数据目录，SnapshotSaves 能带出来。
	cacheFile := filepath.Join(f.svc.store.Root(), "ai", g.ID, back.SnapshotID+".json")
	if _, err := os.Stat(cacheFile); err != nil {
		t.Errorf("cache file: %v", err)
	}
	again, err := f.svc.SnapshotSaves(g.ID, back.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Slots[0].Analysis == nil || again.Slots[0].Analysis.Title != progress.Title {
		t.Errorf("cached analysis = %+v", again.Slots[0].Analysis)
	}
	if again.Slots[1].Analysis != nil {
		t.Errorf("other slot should have no analysis")
	}
	// 设置持久化在设置文件里。
	saved, err := config.Load(f.env.SettingsPath)
	if err != nil || saved.AI.APIKey != "test-key" || saved.AI.Model != "test-model" || saved.AI.BaseURL != server.URL+"/v1" {
		t.Errorf("saved settings = %+v err=%v", saved.AI, err)
	}
}

func TestAnalyzeSlotNeedsConfigAndReportsBadInput(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", `{"progress":5}`)
	g := f.add(save)
	back, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	layout, err := f.svc.SnapshotSaves(g.ID, back.SnapshotID)
	if err != nil || len(layout.Slots) != 1 {
		t.Fatalf("layout=%+v err=%v", layout, err)
	}
	if _, err := f.svc.AnalyzeSlot(g.ID, back.SnapshotID, layout.Slots[0].Key); err == nil || !strings.Contains(err.Error(), "还没有配置 AI 接口") {
		t.Errorf("missing key: err = %v", err)
	}
	if _, err := f.svc.AnalyzeSlot(g.ID, back.SnapshotID, "nope"); err == nil || !strings.Contains(err.Error(), "没有这个存档位") {
		t.Errorf("unknown slot: err = %v", err)
	}
	if err := f.svc.SetAISettings("ftp://bad", "k", "m"); err == nil {
		t.Errorf("bad base url should be rejected")
	}
	if err := f.svc.SetAISettings("", "", ""); err != nil {
		t.Errorf("empty url should fall back to default: %v", err)
	}
	saved, _ := config.Load(f.env.SettingsPath)
	if saved.AI.BaseURL != config.DefaultAIBaseURL || saved.AI.Model != config.DefaultAIModel {
		t.Errorf("defaults = %+v", saved.AI)
	}
}

func TestAnalyzeSlotReportsServerErrors(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", `{"progress":5}`)
	g := f.add(save)
	back, _ := f.svc.SyncBackup(g.ID)
	layout, _ := f.svc.SnapshotSaves(g.ID, back.SnapshotID)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "invalid api key"}})
	}))
	defer server.Close()
	if err := f.svc.SetAISettings(server.URL, "bad", "m"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AnalyzeSlot(g.ID, back.SnapshotID, layout.Slots[0].Key); err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "invalid api key") {
		t.Errorf("server error: %v", err)
	}
	// 失败不写缓存。
	if layout2, _ := f.svc.SnapshotSaves(g.ID, back.SnapshotID); layout2.Slots[0].Analysis != nil {
		t.Errorf("failed analysis must not be cached")
	}
}

func TestParseAIProgress(t *testing.T) {
	p, err := parseAIProgress("答案如下：\n```json\n{\"title\":\"t\",\"summary\":\"s\",\"items\":[{\"label\":\"等级\",\"value\":\"9\"},{\"label\":\"\",\"value\":\"\"}],\"confidence\":\"未知\"}\n```")
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "t" || p.Confidence != "medium" || len(p.Items) != 1 {
		t.Errorf("progress = %+v", p)
	}
	if _, err := parseAIProgress("不是 JSON"); err == nil {
		t.Errorf("non-JSON should fail")
	}
	if _, err := parseAIProgress(`{"title":"","summary":"","items":[]}`); err == nil {
		t.Errorf("empty result should fail")
	}
}
