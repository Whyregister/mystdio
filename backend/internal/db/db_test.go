package db

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestAppLifecycle(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "deck.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	created, err := store.CreateApp(AppItem{Title: "Test", URL: "https://example.test"})
	if err != nil || created.ID == 0 || created.GroupName != "常用网站" || created.CreatedAt == 0 {
		t.Fatalf("CreateApp = %+v, %v", created, err)
	}
	opened, err := store.RecordOpen(created.ID)
	if err != nil || opened.OpenCount != 1 || opened.LastOpenedAt == 0 {
		t.Fatalf("RecordOpen = %+v, %v", opened, err)
	}
	item := *created
	item.Title, item.Monitor = "Updated", true
	updated, err := store.UpdateApp(created.ID, item)
	if err != nil || updated.Title != "Updated" || !updated.Monitor || updated.OpenCount != 1 || updated.LastOpenedAt != opened.LastOpenedAt {
		t.Fatalf("UpdateApp = %+v, %v", updated, err)
	}
	pinned, err := store.TogglePin(created.ID, true)
	if err != nil || !pinned.Pinned {
		t.Fatalf("TogglePin = %+v, %v", pinned, err)
	}
	cleared, err := store.ClearRecent(created.ID)
	if err != nil || cleared.OpenCount != 1 || cleared.LastOpenedAt != 0 {
		t.Fatalf("ClearRecent = %+v, %v", cleared, err)
	}
	apps, err := store.ListApps()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, app := range apps {
		found = found || app.ID == created.ID && app.Pinned && app.Title == "Updated"
	}
	if !found {
		t.Fatal("updated app missing from list")
	}
	if err := store.DeleteApp(created.ID); err != nil {
		t.Fatal(err)
	}
	_, getErr := store.GetApp(created.ID)
	_, updateErr := store.UpdateApp(created.ID, item)
	_, openErr := store.RecordOpen(created.ID)
	_, pinErr := store.TogglePin(created.ID, false)
	_, clearErr := store.ClearRecent(created.ID)
	for name, err := range map[string]error{
		"get": getErr, "update": updateErr, "open": openErr, "pin": pinErr,
		"clear": clearErr, "delete": store.DeleteApp(created.ID),
	} {
		if !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("%s on missing app = %v, want sql.ErrNoRows", name, err)
		}
	}
}
