package storage

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/seed"
)

// Прямые проверки хука шага 19 (помимо сквозных тестов миграции):
//   - повторный вызов seedCatalog после миграции ничего не меняет;
//   - каталоговая ревизия растёт на шаг ровно на единицу;
//   - тип меняют только атрибуты прежних типов (text, text_list) и той же
//     списочности: text → ltext, text_list → ltext_list; локально
//     переотипизированный атрибут и смена списочности не затрагиваются.
func TestSeedCatalogHookSQLite(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, Config{Dialect: "sqlite", DSN: fixtureSQLiteCopy(t, 18)})
	if err != nil {
		t.Fatalf("open fixture copy: %v", err)
	}
	defer db.Close() //nolint:errcheck — тестовое соединение

	// Локальные правки типов до миграции: pinout → enum (не прежний тип),
	// notes → text (иная списочность: сид несёт ltext_list),
	// description → text (прежний тип, та же списочность → станет ltext).
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.exec(ctx, `
UPDATE attributes SET value_type = 'enum' WHERE code = 'pinout';
UPDATE attributes SET value_type = 'text' WHERE code IN ('notes', 'description')`, nil); err != nil {
		t.Fatalf("правки типов: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	before, err := db.LoadSnapshot(ctx)
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	if _, err := db.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	snap, err := db.LoadSnapshot(ctx)
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	if got := snap.Revision; got != before.Revision+1 {
		t.Errorf("каталожная ревизия шага 19: %d → %d, ожидался прирост 1", before.Revision, got)
	}
	for code, want := range map[string]catalog.AttrType{
		"pinout": catalog.AttrEnum, "notes": catalog.AttrText, "description": catalog.AttrLText,
	} {
		if a, ok := snap.Attribute(code); !ok || a.Type != want {
			t.Errorf("%s: тип %s, ожидался %s", code, a.Type, want)
		}
	}
	// Названия переносятся независимо от того, поменян ли тип.
	for _, code := range []string{"pinout", "notes", "description"} {
		key := catalog.DefinitionName(catalog.NameAttributes, code, catalog.NameField)
		if got := snap.NameIn(key, "ru"); got == "" {
			t.Errorf("%s: название не перенесено", code)
		}
	}

	// Повторный вызов хука — без изменений (вставляются только
	// отсутствующие группы).
	tx, err = db.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := seedCatalog(ctx, tx, seed.Catalog()); err != nil {
		t.Fatalf("повторный seedCatalog: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	again, err := db.LoadSnapshot(ctx)
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	if !reflect.DeepEqual(snap.Names, again.Names) || !reflect.DeepEqual(snap.Attributes, again.Attributes) {
		t.Error("повторный вызов seedCatalog изменил каталог")
	}
}

// Шаг 19 на пустом каталоге (SQLite; база ещё не сидировалась): названий
// нет — в том числе словарей, связанных с кодом, — ошибок нет; названия
// принесёт сидирование при открытии.
func TestSeedCatalogEmptySQLite(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, Config{Dialect: "sqlite", DSN: filepath.Join(t.TempDir(), "empty.db")})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close() //nolint:errcheck — тестовое соединение
	if err := db.CreateFixture(ctx, SchemaBaseline); err != nil {
		t.Fatalf("CreateFixture: %v", err)
	}
	if _, err := db.Migrate(ctx); err != nil {
		t.Fatalf("Migrate пустого каталога: %v", err)
	}
	snap, err := db.LoadSnapshot(ctx)
	if err != nil || len(snap.Names) != 0 {
		t.Fatalf("пустой каталог: названий %d (err %v)", len(snap.Names), err)
	}
}
