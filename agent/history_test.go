package main

import (
	"bytes"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func historyConfig(t *testing.T) Config {
	t.Helper()
	var cfg Config
	if !readJSON(filepath.Join("..", "config", "status.json"), &cfg) {
		t.Fatal("не удалось прочитать конфигурацию агента")
	}
	return cfg
}

func TestПривязкиСборокКЖурналу(t *testing.T) {
	cfg := historyConfig(t)
	keys := eventKeys(cfg)
	for _, project := range cfg.Projects {
		for _, b := range project.Builds {
			target, ok := cfg.DeployTargets[b.App]
			if !ok || b.App == "" || target.Project != project.ID || keys[b.App] != project.ID+"::"+b.Title {
				t.Errorf("%s: проверьте app сборки %q", project.ID, b.Title)
			}
		}
	}
	for app, key := range map[string]string{
		"status-site": "status::Страница", "metrics": "metrics::Стек", "cs2-render": "cs2::Рендер видео",
		"cs2-api": "cs2::Сайт и API", "cs2-chain": "cs2::Сбор матчей и бот", "cs2-worker": "cs2::Разбор демок",
	} {
		if keys[app] != key {
			t.Errorf("%s: %q вместо %q", app, keys[app], key)
		}
	}
}

func TestПропускиДоКурсора(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	cfg := historyConfig(t)
	const cursor = 1785924102005
	started := eventBody("metrics", "started", "")
	delete(started, "version")
	writeEventFile(t, dir, cursor-5, "metrics", "started", started)
	for i, app := range []string{"status-site", "cs2-api", "metrics"} {
		writeEventFile(t, dir, cursor-4+int64(i), app, "success", eventBody(app, "success", "v2"))
	}
	writeEventFile(t, dir, cursor-1, "cs2-worker", "failure", eventBody("cs2-worker", "failure", "v3"))
	writeEventFile(t, dir, cursor, "cs2-render", "success", eventBody("cs2-render", "success", "v2"))
	history := map[string][]Release{
		"metrics::Стек":    {{Version: "v1", At: "2026-08-03T11:00:00Z"}},
		"status::Страница": {{Version: "v3", At: "2026-08-06T11:00:00Z"}},
	}
	state := State{EventsMs: cursor}
	updateHistory(dir, cfg, &state, history, now)
	if !state.HistoryIndexed || state.EventsMs != cursor {
		t.Fatalf("курсор: %+v", state)
	}
	if got := history["metrics::Стек"]; len(got) != 2 || got[0].Version != "v2" || got[0].EventID == "" || got[1].Version != "v1" {
		t.Fatalf("история метрик: %+v", got)
	}
	if got := history["status::Страница"]; len(got) != 1 || got[0].Version != "v3" {
		t.Fatalf("старая версия вытеснила новую: %+v", got)
	}
	if len(history["cs2::Сайт и API"]) != 1 || len(history["cs2::Рендер видео"]) != 1 || len(history["cs2::Разбор демок"]) != 0 {
		t.Fatalf("история: %+v", history)
	}

	// Совпавшая миллисекунда не должна потеряться, а второй импорт старых
	// событий и дубли прочитанных событий недопустимы.
	writeEventFile(t, dir, cursor-6, "cs2-chain", "success", eventBody("cs2-chain", "success", "v1"))
	writeEventFile(t, dir, cursor, "cs2-worker", "success", eventBody("cs2-worker", "success", "v4"))
	updateHistory(dir, cfg, &state, history, now)
	if len(history["cs2::Сбор матчей и бот"]) != 0 || len(history["cs2::Разбор демок"]) != 1 || len(history["cs2::Рендер видео"]) != 1 {
		t.Fatalf("повторный обход: %+v", history)
	}
	var empty State
	fresh := map[string][]Release{}
	updateHistory(dir, cfg, &empty, fresh, now)
	if !empty.HistoryIndexed || empty.EventsMs != cursor || len(fresh) != 0 {
		t.Fatalf("холодный старт: %+v, %+v", empty, fresh)
	}
}

func TestПодтвержденияОднойВыкатки(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	cfg := historyConfig(t)
	history := map[string][]Release{}
	state := State{EventsMs: 1785924102000, HistoryIndexed: true}
	local := eventBody("metrics", "success", "v1")
	local["source"] = "local"
	writeEventFile(t, dir, state.EventsMs+1, "metrics", "success", local)
	updateHistory(dir, cfg, &state, history, now)
	if len(history["metrics::Стек"]) != 1 {
		t.Fatal("не учтено подтверждение с сервера")
	}
	ci := eventBody("metrics", "success", "v1")
	ci["id"] = strings.Repeat("c", 64)
	ci["changelog"] = []string{"Описание"}
	writeEventFile(t, dir, state.EventsMs+1, "metrics", "success", ci)
	updateHistory(dir, cfg, &state, history, now.Add(time.Minute))
	got := history["metrics::Стек"]
	if len(got) != 1 || got[0].EventID != ci["id"] || len(got[0].Changelog) != 1 || got[0].Seen != now.Format(time.RFC3339) {
		t.Fatalf("пара подтверждений: %+v", got)
	}
	local["id"] = strings.Repeat("e", 64)
	local["group"] = strings.Repeat("f", 64)
	writeEventFile(t, dir, state.EventsMs+1, "metrics", "success", local)
	updateHistory(dir, cfg, &state, history, now.Add(2*time.Minute))
	if len(history["metrics::Стек"]) != 2 {
		t.Fatal("потеряна повторная выкатка той же версии")
	}
}

func TestСводкаПодтверждённыхВыкаток(t *testing.T) {
	b := Build{Type: "events", Title: "API"}
	if got := buildSummary(b, http.DefaultClient, []Release{{Version: "v1"}}); got.Version != "" {
		t.Fatal("версия появилась без события")
	}
	history := []Release{{Version: "v2", At: "2026-10-12T08:20:00Z", EventID: strings.Repeat("a", 64), SuccessGroup: strings.Repeat("b", 64), LocalSuccess: true}}
	got := buildSummary(b, http.DefaultClient, history)
	if got.Version != "v2" || got.At != history[0].At || len(got.History) != 1 || got.History[0].SuccessGroup != "" || got.History[0].LocalSuccess {
		t.Fatalf("сводка: %+v", got)
	}
	if got := buildSummary(Build{Type: "release"}, http.DefaultClient, history); got.Version != "" {
		t.Fatal("история подменила наблюдаемую версию")
	}
}

func TestНеизвестнаяЦельИПропускВЖурналеБезПовторногоШума(t *testing.T) {
	var logs bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)
	dir := t.TempDir()
	now := time.Now().UTC()
	state := State{EventsMs: 1785924102000, HistoryIndexed: true}
	writeEventFile(t, dir, state.EventsMs+1, "other", "success", eventBody("other", "success", "v1"))
	for i := range 3 {
		updateHistory(dir, Config{}, &state, map[string][]Release{}, now)
		a := newAnomalyTracker(state.Unexplained)
		kind, _ := a.check("test", "v1", nil, now.Add(time.Duration(i)*2*anomalyGrace))
		if i > 0 && kind != anomalyNoEvent {
			t.Fatal("из сводки пропало предупреждение")
		}
		state.Unexplained = a.next
	}
	for _, warning := range []string{"не найдена в конфиге", "аномалия:"} {
		if strings.Count(logs.String(), warning) != 1 {
			t.Errorf("предупреждение %q: %s", warning, logs.String())
		}
	}
}
