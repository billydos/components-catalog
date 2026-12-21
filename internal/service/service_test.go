package service

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/storage"
	"github.com/billydos/components-catalog/internal/testutil"
)

// Интеграционный набор этапа 3 (план работ 3.2–3.8): один и тот же набор
// на SQLite (память/файл) и PostgreSQL (локально по CATALOG_TEST_POSTGRES_DSN).
// Тексты сообщений — дословный контракт.

// configFactory — фабрика конфигураций: каждый подтест получает свежую базу.
type configFactory func(t *testing.T) Config

func memoryConfig(t *testing.T) Config {
	t.Helper()
	return Config{Dialect: "sqlite", DSN: ":memory:", EnsureCreated: true}
}

func fileConfig(t *testing.T) Config {
	t.Helper()
	return Config{Dialect: "sqlite", DSN: filepath.Join(t.TempDir(), "catalog.db"), EnsureCreated: true}
}

func postgresConfig(t *testing.T) Config {
	t.Helper()
	dsn := testutil.PostgresDSN(t)
	testutil.DropAllTables(t, dsn)
	return Config{Dialect: "postgres", DSN: dsn, EnsureCreated: true}
}

func TestIntegrationSQLiteMemory(t *testing.T) { runSuite(t, memoryConfig) }
func TestIntegrationSQLiteFile(t *testing.T)   { runSuite(t, fileConfig) }
func TestIntegrationPostgres(t *testing.T)     { runSuite(t, postgresConfig) }

// migratedPostgresConfig — фабрика интеграционного набора против базы,
// поднятой миграцией фикстуры, а не EnsureCreated (план 09 §9): схема
// версии SchemaBaseline замороженным срезом DDL (CreateFixture) →
// Migrate; сиды применяет штатное открытие набора (EnsureCreated на
// пустом каталоге). Инвариант «мигрированная база неотличима для
// сервисов» прогоняется полным набором, а не точечной эквивалентностью
// схемы.
func migratedPostgresConfig(t *testing.T) Config {
	t.Helper()
	dsn := testutil.PostgresDSN(t)
	testutil.DropAllTables(t, dsn)
	db, err := storage.Open(context.Background(), storage.Config{Dialect: "postgres", DSN: dsn})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close() //nolint:errcheck — подключение только подъёма базы
	if err := db.CreateFixture(context.Background(), storage.SchemaBaseline); err != nil {
		t.Fatalf("CreateFixture: %v", err)
	}
	if _, err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return Config{Dialect: "postgres", DSN: dsn, EnsureCreated: true}
}

func TestIntegrationPostgresMigrated(t *testing.T) { runSuite(t, migratedPostgresConfig) }

// Помощники построения данных.

func ptr[T any](v T) *T { return &v }

func attrText(code, v string) catalog.AttributeValue {
	return catalog.AttributeValue{Attribute: code, Text: &v}
}

func attrNum(code string, v float64) catalog.AttributeValue {
	return catalog.AttributeValue{Attribute: code, Num: &v}
}

// attrTexts — значение атрибута типа text_list (список заметок).
func attrTexts(code string, items ...string) catalog.AttributeValue {
	return catalog.AttributeValue{Attribute: code, Texts: items}
}

func cond(code string, v float64) catalog.ConditionValue {
	return catalog.ConditionValue{Condition: code, Value: v}
}

func section(name string, vals ...catalog.ParameterValue) SectionInput {
	return SectionInput{Section: name, Values: vals}
}

func pvExact(code string, v float64, conds ...catalog.ConditionValue) catalog.ParameterValue {
	return catalog.ParameterValue{Parameter: code, Exact: &v, Conditions: conds}
}

func pvRange(code string, min, max float64, conds ...catalog.ConditionValue) catalog.ParameterValue {
	return catalog.ParameterValue{Parameter: code, Min: &min, Max: &max, Conditions: conds}
}

func pvAtMost(code string, max float64, conds ...catalog.ConditionValue) catalog.ParameterValue {
	return catalog.ParameterValue{Parameter: code, Max: &max, Conditions: conds}
}

func pvAtLeast(code string, min float64, conds ...catalog.ConditionValue) catalog.ParameterValue {
	return catalog.ParameterValue{Parameter: code, Min: &min, Conditions: conds}
}

func pvText(code, v string) catalog.ParameterValue {
	return catalog.ParameterValue{Parameter: code, Text: &v}
}

func mustUpsert(t *testing.T, svc *DeviceService, in DeviceInput) Outcome {
	t.Helper()
	out, err := svc.Upsert(context.Background(), in)
	if err != nil {
		t.Fatalf("upsert %q: %v", in.Name, err)
	}
	return out
}

func wantDomainError(t *testing.T, err error, code domain.Code, message string) {
	t.Helper()
	if err == nil {
		t.Fatalf("ожидалась ошибка %s, получен nil", code)
	}
	de, ok := domain.AsError(err)
	if !ok {
		t.Fatalf("ожидалась *domain.Error, получено %v", err)
	}
	if de.Code != code {
		t.Fatalf("код: %s, ожидался %s (%s)", de.Code, code, de.Message)
	}
	if de.Message != message {
		t.Fatalf("текст: %q, ожидался %q", de.Message, message)
	}
}

func openSuiteApp(t *testing.T, factory configFactory) *App {
	t.Helper()
	app, err := Open(context.Background(), factory(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { app.Close() })
	return app
}

// seedTransistors — базовые записи для тестов поиска и аналогов.
func seedTransistors(t *testing.T, svc *DeviceService) {
	t.Helper()
	mustUpsert(t, svc, DeviceInput{
		Name: "КТ315Б",
		Attributes: []catalog.AttributeValue{
			attrText("structure", "npn"), attrNum("yearFrom", 1967), attrNum("yearTo", 1992),
		},
		Sections: []SectionInput{
			section("parameters",
				pvRange("hfe", 50, 350, cond("Vce", 10), cond("Ic", 1)),
				pvAtMost("Icbo", 0.5, cond("Vcb", 10), cond("temp", 25))),
			section("ratings",
				pvExact("VceoMax", 20), pvRange("Temp", -60, 100)),
		},
		Manufacturers: &[]string{"Восход", "Терма"},
	})
	mustUpsert(t, svc, DeviceInput{
		Name: "BC547B",
		Attributes: []catalog.AttributeValue{
			attrText("structure", "npn"), attrText("package", "TO-92"),
		},
		Sections: []SectionInput{
			section("parameters",
				pvRange("hfe", 200, 450, cond("Vce", 5), cond("Ic", 2)),
				pvAtLeast("fT", 300000000, cond("Vce", 5), cond("Ic", 2))),
			section("ratings", pvExact("VceoMax", 45), pvExact("IcMax", 100)),
		},
	})
	mpFields := []domain.Field{
		domain.TextField("series", "МП"),
		domain.NumField("dev_number", 39),
	}
	mustUpsert(t, svc, DeviceInput{
		Name:   "МП39",
		System: domain.SystemOther,
		Kind:   domain.KindTransistor,
		Fields: &mpFields,
		Attributes: []catalog.AttributeValue{
			attrText("structure", "pnp"), attrText("description", "низкочастотный"),
		},
		Sections: []SectionInput{
			section("parameters", pvRange("hfe", 20, 50, cond("Vce", 5), cond("Ic", 5))),
			section("ratings", pvExact("VceoMax", 15), pvExact("PcMax", 150)),
		},
	})
}

func runSuite(t *testing.T, factory configFactory) {
	t.Run("upsert sections", func(t *testing.T) { suiteUpsertSections(t, factory) })
	t.Run("attributes text_list", func(t *testing.T) { suiteAttrTextList(t, factory) })
	t.Run("localized attributes", func(t *testing.T) { suiteLocalizedAttributes(t, factory) })
	t.Run("empty section idempotent", func(t *testing.T) { suiteEmptySectionIdempotent(t, factory) })
	t.Run("concurrent catalog names", func(t *testing.T) { suiteConcurrentNames(t, factory) })
	t.Run("catalog enum names", func(t *testing.T) { suiteCatalogEnumNames(t, factory) })
	t.Run("atomic on error", func(t *testing.T) { suiteAtomicOnError(t, factory) })
	t.Run("write phase rollback", func(t *testing.T) { suiteWritePhaseRollback(t, factory) })
	t.Run("variants", func(t *testing.T) { suiteVariants(t, factory) })
	t.Run("variant section order", func(t *testing.T) { suiteVariantSectionOrder(t, factory) })
	t.Run("variant attributes", func(t *testing.T) { suiteVariantAttributes(t, factory) })
	t.Run("variant filters", func(t *testing.T) { suiteVariantFilters(t, factory) })
	t.Run("analogs", func(t *testing.T) { suiteAnalogs(t, factory) })
	t.Run("synonyms", func(t *testing.T) { suiteSynonyms(t, factory) })
	t.Run("find", func(t *testing.T) { suiteFind(t, factory) })
	t.Run("get by ids", func(t *testing.T) { suiteGetByIDs(t, factory) })
	t.Run("sources registry", func(t *testing.T) { suiteSources(t, factory) })
	t.Run("search", func(t *testing.T) { suiteSearch(t, factory) })
	t.Run("search validation", func(t *testing.T) { suiteSearchValidation(t, factory) })
	t.Run("search values", func(t *testing.T) { suiteSearchValues(t, factory) })
	t.Run("delete cascade", func(t *testing.T) { suiteDeleteCascade(t, factory) })
	t.Run("create", func(t *testing.T) { suiteCreate(t, factory) })
	t.Run("fields rewrite on update", func(t *testing.T) { suiteFieldsRewriteOnUpdate(t, factory) })
	t.Run("revisions", func(t *testing.T) { suiteRevisions(t, factory) })
	t.Run("change feed", func(t *testing.T) { suiteChangeFeed(t, factory) })
	t.Run("rename", func(t *testing.T) { suiteRename(t, factory) })
	t.Run("parameter stats", func(t *testing.T) { suiteParameterStats(t, factory) })
	t.Run("catalog import", func(t *testing.T) { suiteCatalogImport(t, factory) })
	t.Run("LegacyConditionUnit", func(t *testing.T) { suiteLegacyConditionUnit(t, factory) })
	t.Run("classification fields", func(t *testing.T) { suiteClassificationFields(t, factory) })
	t.Run("parse and suggest", func(t *testing.T) { suiteParseSuggest(t, factory) })
	t.Run("type group", func(t *testing.T) { suiteTypeGroup(t, factory) })
}

// suiteUpsertSections — семантика секций: замена целиком, очистка, Skipped
// по каноническому сравнению слитого состояния.
func suiteUpsertSections(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	in := DeviceInput{
		Name: "КТ315Б",
		Attributes: []catalog.AttributeValue{
			attrText("structure", "npn"), attrNum("yearFrom", 1967), attrNum("yearTo", 1992),
		},
		Sections: []SectionInput{
			section("parameters",
				pvRange("hfe", 50, 350, cond("Vce", 10), cond("Ic", 1)),
				pvAtMost("Icbo", 0.5, cond("Vcb", 10), cond("temp", 25))),
			section("ratings", pvExact("VceoMax", 20), pvRange("Temp", -60, 100)),
		},
		Manufacturers: &[]string{"Восход", "Терма"},
	}
	if out := mustUpsert(t, svc, in); out != OutcomeAdded {
		t.Fatalf("исход: %s, ожидался Added", out)
	}

	card, ok, err := svc.Get(ctx, "transistor", "КТ315Б")
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if card.System != domain.SystemGost || card.Kind != domain.KindTransistor {
		t.Fatalf("карточка: system=%s kind=%s", card.System, card.Kind)
	}
	field := func(name string) (domain.Field, bool) { return card.FieldByName(name) }
	if f, ok := field("material"); !ok || f.String() != "si" {
		t.Fatalf("поле material: %+v", f)
	}
	if f, ok := field("subclass"); !ok || f.String() != "bjt" {
		t.Fatalf("поле subclass: %+v", f)
	}
	if f, ok := field("dev_number"); !ok || f.String() != "315" {
		t.Fatalf("поле dev_number: %+v", f)
	}
	if len(card.Attributes) != 3 ||
		card.Attributes[0].Code != "structure" || *card.Attributes[0].Text != "npn" ||
		card.Attributes[2].Code != "yearTo" || *card.Attributes[2].Num != 1992 {
		t.Fatalf("атрибуты: %+v", card.Attributes)
	}
	if len(card.Groups) != 2 ||
		card.Groups[0].Section != "parameters" || len(card.Groups[0].Values) != 2 ||
		card.Groups[1].Section != "ratings" || len(card.Groups[1].Values) != 2 {
		t.Fatalf("группы: %+v", card.Groups)
	}
	hfe := card.Groups[0].Values[0]
	if *hfe.Min != 50 || *hfe.Max != 350 || len(hfe.Conditions) != 2 ||
		hfe.Conditions[0] != cond("Ic", 1) || hfe.Conditions[1] != cond("Vce", 10) {
		t.Fatalf("hfe: %+v", hfe)
	}
	if !slices.Equal(card.Manufacturers, []string{"Восход", "Терма"}) {
		t.Fatalf("производители: %v", card.Manufacturers)
	}

	// Повтор того же входа — Skipped, ревизии не меняются.
	_, dataBefore, _ := app.Revisions(ctx)
	if out := mustUpsert(t, svc, in); out != OutcomeSkipped {
		t.Fatalf("повтор: %s, ожидался Skipped", out)
	}
	if _, dataAfter, _ := app.Revisions(ctx); dataAfter != dataBefore {
		t.Fatalf("data_revision изменился при Skipped: %d → %d", dataBefore, dataAfter)
	}

	// Секция attributes задана — замена целиком; параметры не тронуты.
	if out := mustUpsert(t, svc, DeviceInput{
		Name:       "КТ315Б",
		Attributes: []catalog.AttributeValue{attrText("package", "КТ-13")},
	}); out != OutcomeUpdatedExisting {
		t.Fatalf("замена атрибутов: %s", out)
	}
	card, _, _ = svc.Get(ctx, "transistor", "КТ315Б")
	if len(card.Attributes) != 1 || card.Attributes[0].Code != "package" {
		t.Fatalf("атрибуты после замены: %+v", card.Attributes)
	}
	if len(card.Groups[0].Values) != 2 || len(card.Groups[1].Values) != 2 {
		t.Fatalf("параметры затронуты заменой атрибутов: %+v", card.Groups)
	}

	// Пустая секция — очистить только свою группу.
	if out := mustUpsert(t, svc, DeviceInput{
		Name:     "КТ315Б",
		Sections: []SectionInput{{Section: "parameters"}},
	}); out != OutcomeUpdatedExisting {
		t.Fatalf("очистка секции: %s", out)
	}
	card, _, _ = svc.Get(ctx, "transistor", "КТ315Б")
	if len(card.Groups) != 1 || card.Groups[0].Section != "ratings" {
		t.Fatalf("группы после очистки parameters: %+v", card.Groups)
	}

	// Полная очистка атрибутов пустым списком.
	if out := mustUpsert(t, svc, DeviceInput{
		Name:       "КТ315Б",
		Attributes: []catalog.AttributeValue{},
	}); out != OutcomeUpdatedExisting {
		t.Fatalf("очистка атрибутов: %s", out)
	}
	card, _, _ = svc.Get(ctx, "transistor", "КТ315Б")
	if len(card.Attributes) != 0 {
		t.Fatalf("атрибуты после очистки: %+v", card.Attributes)
	}
	if !slices.Equal(card.Manufacturers, []string{"Восход", "Терма"}) {
		t.Fatalf("производители затронуты: %v", card.Manufacturers)
	}
}

// suiteAttrTextList — атрибут типа text_list (notes): карточка возвращает
// список заметок Texts в порядке наполнения; повторный вход с теми же
// заметками — Skipped, другой порядок — замена (порядок значим), ошибка
// в элементе — запись не применяется.
func suiteAttrTextList(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	in := DeviceInput{
		Name: "С2-33Н",
		Attributes: []catalog.AttributeValue{
			attrTexts("notes", "снижение мощности при нагреве", "серия 05"),
		},
	}
	if out := mustUpsert(t, svc, in); out != OutcomeAdded {
		t.Fatalf("исход: %s, ожидался Added", out)
	}
	card, ok, err := svc.Get(ctx, "resistor", "С2-33Н")
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if len(card.Attributes) != 1 || card.Attributes[0].Code != "notes" ||
		!slices.Equal(card.Attributes[0].Texts, []string{"снижение мощности при нагреве", "серия 05"}) {
		t.Fatalf("атрибуты: %+v", card.Attributes)
	}

	// Повтор того же входа — Skipped (порядок и текст заметок совпадают).
	if out := mustUpsert(t, svc, in); out != OutcomeSkipped {
		t.Fatalf("повтор: %s, ожидался Skipped", out)
	}

	// Другой порядок — замена: порядок списка значим.
	if out := mustUpsert(t, svc, DeviceInput{
		Name:       "С2-33Н",
		Attributes: []catalog.AttributeValue{attrTexts("notes", "серия 05", "снижение мощности при нагреве")},
	}); out != OutcomeUpdatedExisting {
		t.Fatalf("переупорядочивание: %s, ожидался UpdatedExisting", out)
	}
	card, _, _ = svc.Get(ctx, "resistor", "С2-33Н")
	if !slices.Equal(card.Attributes[0].Texts, []string{"серия 05", "снижение мощности при нагреве"}) {
		t.Fatalf("заметки после переупорядочивания: %+v", card.Attributes[0])
	}

	// Ошибка значения (повтор элемента) — запись не применяется вовсе.
	_, err = svc.Upsert(ctx, DeviceInput{
		Name:       "С2-33Н",
		Attributes: []catalog.AttributeValue{attrTexts("notes", "серия 05", "серия 05")},
	})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"attribute «notes»: duplicate list item «серия 05»")
	card, _, _ = svc.Get(ctx, "resistor", "С2-33Н")
	if len(card.Attributes[0].Texts) != 2 {
		t.Fatalf("заметки изменились при ошибке: %+v", card.Attributes[0])
	}
}

// suiteAtomicOnError — ошибка в значении секции: запись не применяется
// вовсе (частичное применение запрещено).
func suiteAtomicOnError(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices
	seedTransistors(t, svc)

	// Неположительное точное значение и неверная комбинация условий.
	_, err := svc.Upsert(ctx, DeviceInput{
		Name: "КТ315Б",
		Sections: []SectionInput{
			section("ratings", pvExact("VceoMax", 0), pvRange("Temp", -60, 100)),
		},
	})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"parameter «VceoMax»: value of key value must be positive")

	_, err = svc.Upsert(ctx, DeviceInput{
		Name:     "КТ315Б",
		Sections: []SectionInput{section("parameters", pvRange("hfe", 50, 350))},
	})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"parameter «hfe»: the combination of conditions does not match any condition set of the parameter")

	// Запись не изменилась.
	card, _, _ := svc.Get(ctx, "transistor", "КТ315Б")
	if len(card.Groups[0].Values) != 2 || len(card.Groups[1].Values) != 2 {
		t.Fatalf("запись изменилась при ошибке секции: %+v", card.Groups)
	}
	if len(card.Attributes) != 3 {
		t.Fatalf("атрибуты изменились при ошибке секции: %+v", card.Attributes)
	}

	// min > max — ошибка формы значения (слитое состояние).
	_, err = svc.Upsert(ctx, DeviceInput{
		Name:     "КТ315Б",
		Sections: []SectionInput{section("ratings", pvRange("Temp", 100, 50), pvExact("VceoMax", 25))},
	})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"parameter «Temp»: min exceeds max")

	// Дубликаты и пустые значения входа.
	_, err = svc.Upsert(ctx, DeviceInput{
		Name:       "КТ315Б",
		Attributes: []catalog.AttributeValue{attrText("package", "X"), attrText("package", "Y")},
	})
	wantDomainError(t, err, domain.CodeValidationFailed, "attribute «package» is set more than once")

	names := []string{"Восход", " Восход "}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "КТ315Б", Manufacturers: &names})
	wantDomainError(t, err, domain.CodeValidationFailed, "manufacturer «Восход» is set more than once")

	empty := []string{" "}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "КТ315Б", Manufacturers: &empty})
	wantDomainError(t, err, domain.CodeValidationFailed, "empty manufacturer name")

	// Неизвестная секция.
	_, err = svc.Upsert(ctx, DeviceInput{
		Name:     "КТ315Б",
		Sections: []SectionInput{{Section: "nosuch"}},
	})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"section «nosuch» does not match any catalog group")

	// Несовпадение системы.
	_, err = svc.Upsert(ctx, DeviceInput{Name: "КТ315Б", System: domain.SystemPro})
	wantDomainError(t, err, domain.CodeDesignationMismatch,
		"designation «КТ315Б» does not match designation system pro")
}

// suiteWritePhaseRollback — сбой посреди применения записи (после первых
// DML) не оставляет транзакцию записи открытой: запись не применяется
// вовсе, следующая запись проходит (на SQLite единственное соединение
// записи — утечка блокировала бы его навсегда, на postgres оставался бы
// idle-in-transaction с блокировками). Сбой воспроизводится
// снимком-переопределением с параметром, отсутствующим в БД (механизм
// dry-run расширенного каталога): валидация проходит по снимку, вставка
// значения падает на внешнем ключе parameter_values(parameter_code).
// Саму утечку детектируют SQLite-ноги (зависание единственного
// соединения); postgres-пул допускает следующую запись и без отката —
// на этой ноге тест проверяет лишь атомарность применения.
func suiteWritePhaseRollback(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	base, err := app.cache.Snapshot(ctx)
	if err != nil {
		t.Fatalf("снимок каталога: %v", err)
	}
	group, ok := base.GroupBySection("parameters")
	if !ok {
		t.Fatal("группа секции parameters не найдена в сиде")
	}
	hypo, probs := catalog.ApplyCatalog(base, catalog.Input{
		Parameters: []catalog.ParameterDef{{
			Code: "zzHypo", Group: group.Code, ValueType: catalog.ValueRange, Active: true,
		}},
	})
	if len(probs) > 0 {
		t.Fatalf("гипотетический снимок: %v", probs[0].Err())
	}

	_, err = svc.applyUpsert(ctx, DeviceInput{
		Name:     "КТ315Б",
		Sections: []SectionInput{section("parameters", pvRange("zzHypo", 1, 2))},
	}, hypo, PendingDesignations{}, true, false)
	if err == nil {
		t.Fatal("ожидалась ошибка применения, получен nil")
	}

	// Запись не применилась вовсе и соединение записи свободно:
	// ограниченный контекст превращает зависание на утёкшей транзакции
	// в ошибку, а не в вечное ожидание.
	bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, ok, err := svc.Get(bounded, "transistor", "КТ315Б"); err != nil {
		t.Fatalf("чтение после сбоя применения: %v (утечка транзакции записи?)", err)
	} else if ok {
		t.Fatal("запись применилась несмотря на сбой")
	}
	if out, err := svc.Upsert(bounded, DeviceInput{
		Name:       "КТ315Б",
		Attributes: []catalog.AttributeValue{attrText("structure", "npn")},
	}); err != nil || out != OutcomeAdded {
		t.Fatalf("запись после сбоя применения: out=%s err=%v (утечка транзакции записи?)", out, err)
	}
}

// suiteVariants — исполнения: матрица в карточке, полная замена секции,
// ошибки правил вариантов.
func suiteVariants(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	resistor := DeviceInput{
		Name: "С2-33Н",
		Sections: []SectionInput{
			section("parameters", pvRange("Rnom", 1, 10000000), pvAtMost("Tolerance", 5)),
			section("ratings", pvRange("Temp", -60, 125)),
		},
		Variants: &[]VariantInput{
			{
				Label: "0.125 Вт",
				Sections: []SectionInput{
					section("ratings", pvExact("Pnom", 0.125), pvExact("Vmax", 250)),
					section("dimensions", pvExact("massMax", 0.15)),
				},
			},
			{
				Label: "1 Вт",
				Sections: []SectionInput{
					section("ratings", pvExact("Pnom", 1), pvExact("Vmax", 500)),
					section("dimensions", pvExact("massMax", 0.8)),
				},
			},
		},
	}
	if out := mustUpsert(t, svc, resistor); out != OutcomeAdded {
		t.Fatalf("исход: %s", out)
	}
	card, _, _ := svc.Get(ctx, "resistor", "С2-33Н")
	if len(card.Variants) != 2 || card.Variants[0].Label != "0.125 Вт" {
		t.Fatalf("варианты: %+v", card.Variants)
	}
	// Матрица: у исполнения свои группы (ratings + dimensions).
	if len(card.Variants[0].Groups) != 2 ||
		card.Variants[0].Groups[0].Section != "ratings" ||
		card.Variants[0].Groups[1].Section != "dimensions" {
		t.Fatalf("группы варианта: %+v", card.Variants[0].Groups)
	}
	pnom := card.Variants[0].Groups[0].Values[0]
	if pnom.Parameter != "Pnom" || *pnom.Exact != 0.125 {
		t.Fatalf("Pnom: %+v", pnom)
	}

	// Полная замена набора исполнений (вместе со значениями).
	replaced := []VariantInput{{
		Label:    "2 Вт",
		Sections: []SectionInput{section("ratings", pvExact("Pnom", 2))},
	}}
	if out := mustUpsert(t, svc, DeviceInput{Name: "С2-33Н", Variants: &replaced}); out != OutcomeUpdatedExisting {
		t.Fatalf("замена вариантов: %s", out)
	}
	card, _, _ = svc.Get(ctx, "resistor", "С2-33Н")
	if len(card.Variants) != 1 || card.Variants[0].Label != "2 Вт" ||
		len(card.Variants[0].Groups[0].Values) != 1 {
		t.Fatalf("варианты после замены: %+v", card.Variants)
	}
	// Данные типа в целом не затронуты.
	if len(card.Groups[0].Values) != 2 {
		t.Fatalf("тип затронут заменой вариантов: %+v", card.Groups)
	}

	// Очистка исполнений.
	empty := []VariantInput{}
	if out := mustUpsert(t, svc, DeviceInput{Name: "С2-33Н", Variants: &empty}); out != OutcomeUpdatedExisting {
		t.Fatalf("очистка вариантов: %s", out)
	}
	card, _, _ = svc.Get(ctx, "resistor", "С2-33Н")
	if len(card.Variants) != 0 {
		t.Fatalf("варианты после очистки: %+v", card.Variants)
	}

	// Вариант без Pnom — ошибка правила.
	badVariants := []VariantInput{{Label: "0.5 Вт", Sections: []SectionInput{
		section("ratings", pvExact("Vmax", 350)),
	}}}
	_, err := svc.Upsert(ctx, DeviceInput{Name: "С2-33Н", Variants: &badVariants})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"variant «0.5 Вт»: mandatory parameter Pnom is missing")

	// Транзисторы — без исполнений.
	tv := []VariantInput{{Label: "x", Sections: []SectionInput{
		section("ratings", pvExact("VceoMax", 20)),
	}}}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "КТ315Б", Variants: &tv})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"kind transistor does not support variants")

	// Матрица конденсатора: вариант обязан иметь Vnom и Cnom.
	cv := []VariantInput{{Label: "25 В", Sections: []SectionInput{
		section("parameters", pvExact("Vnom", 25)),
	}}}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "К50-35", Variants: &cv})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"variant «25 В»: mandatory parameter Cnom is missing")
}

// suiteVariantSectionOrder — порядок секций и разных параметров внутри
// секции значимостью не обладает (docs/fill-format.md §4: параметры
// внутри секции упорядочены каталогом): вход с секциями и параметрами
// в порядке, отличном от каталожного, повтор того же входа и тот же
// набор в каноническом порядке (форма экспорта) — Skipped без записи;
// относительный порядок одноимённых строк одного параметра значим —
// перестановка обновляет; карточка отображает параметры в порядке
// каталога независимо от порядка входа.
func suiteVariantSectionOrder(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	base := func(sections []SectionInput, variants []VariantInput) DeviceInput {
		return DeviceInput{
			Name:     "С2-33Н",
			Sections: sections,
			Variants: &variants,
		}
	}
	recordSections := []SectionInput{
		section("parameters", pvRange("Rnom", 1, 10000000), pvAtMost("Tolerance", 5)),
		section("ratings", pvRange("Temp", -60, 125)),
	}
	// Секции исполнения и параметры внутри секции в порядке файла
	// наполнения: dimensions до ratings (каталожный порядок групп —
	// ratings, dimensions), Vmax до Pnom (каталожный порядок параметров —
	// Pnom, Vmax).
	fileOrder := []VariantInput{{
		Label: "0.5 Вт",
		Sections: []SectionInput{
			section("dimensions", pvExact("massMax", 0.15)),
			section("ratings", pvExact("Vmax", 350), pvExact("Pnom", 0.5)),
		},
	}}
	if out := mustUpsert(t, svc, base(recordSections, fileOrder)); out != OutcomeAdded {
		t.Fatalf("исход: %s", out)
	}
	if out := mustUpsert(t, svc, base(recordSections, fileOrder)); out != OutcomeSkipped {
		t.Fatalf("повтор того же входа: %s", out)
	}
	// Тот же набор в каноническом порядке секций и параметров (форма
	// экспорта) — Skipped: round-trip не меняет состояние.
	canonical := []VariantInput{{
		Label: "0.5 Вт",
		Sections: []SectionInput{
			section("ratings", pvExact("Pnom", 0.5), pvExact("Vmax", 350)),
			section("dimensions", pvExact("massMax", 0.15)),
		},
	}}
	if out := mustUpsert(t, svc, base(recordSections, canonical)); out != OutcomeSkipped {
		t.Fatalf("канонический порядок: %s", out)
	}
	// Перестановка разных параметров в секциях записи — тоже Skipped.
	shuffledRecord := []SectionInput{
		section("ratings", pvRange("Temp", -60, 125)),
		section("parameters", pvAtMost("Tolerance", 5), pvRange("Rnom", 1, 10000000)),
	}
	if out := mustUpsert(t, svc, base(shuffledRecord, fileOrder)); out != OutcomeSkipped {
		t.Fatalf("перестановка параметров в секциях записи: %s", out)
	}
	// Карточка: группы — в порядке каталога, параметры внутри группы —
	// в порядке каталога: в файле Vmax шёл до Pnom — карточка показывает
	// Pnom, Vmax.
	card, _, _ := svc.Get(ctx, "resistor", "С2-33Н")
	if len(card.Variants) != 1 || len(card.Variants[0].Groups) != 2 ||
		card.Variants[0].Groups[0].Section != "ratings" ||
		card.Variants[0].Groups[1].Section != "dimensions" {
		t.Fatalf("группы исполнения: %+v", card.Variants)
	}
	ratings := card.Variants[0].Groups[0].Values
	if len(ratings) != 2 || ratings[0].Parameter != "Pnom" || ratings[1].Parameter != "Vmax" {
		t.Fatalf("порядок параметров каталога: %+v", ratings)
	}
	// Относительный порядок одноимённых строк одного параметра значим
	// (строки различаются условиями — «Icbo при 25 °C и при 85 °C»;
	// порядок строк на карточке — docs/fill-format.md §4): перестановка —
	// обновление, повтор перестановки — Skipped.
	icbo25 := pvAtMost("Icbo", 0.5, cond("Vcb", 10), cond("temp", 25))
	icbo85 := pvAtMost("Icbo", 1, cond("Vcb", 10), cond("temp", 85))
	tr := func(vals ...catalog.ParameterValue) DeviceInput {
		return DeviceInput{
			Name:       "КТ315Б",
			Attributes: []catalog.AttributeValue{attrText("structure", "npn")},
			Sections:   []SectionInput{section("parameters", vals...)},
		}
	}
	if out := mustUpsert(t, svc, tr(icbo25, icbo85)); out != OutcomeAdded {
		t.Fatalf("одноимённые строки: %s", out)
	}
	if out := mustUpsert(t, svc, tr(icbo85, icbo25)); out != OutcomeUpdatedExisting {
		t.Fatalf("перестановка одноимённых строк: %s", out)
	}
	if out := mustUpsert(t, svc, tr(icbo85, icbo25)); out != OutcomeSkipped {
		t.Fatalf("повтор перестановки одноимённых строк: %s", out)
	}
	// Одноимённые строки на карточке — в порядке входа (перестановка
	// применилась: сначала 85 °C, затем 25 °C).
	trCard, _, _ := svc.Get(ctx, "transistor", "КТ315Б")
	if len(trCard.Groups) == 0 || len(trCard.Groups[0].Values) != 2 {
		t.Fatalf("значения КТ315Б: %+v", trCard.Groups)
	}
	icbo := trCard.Groups[0].Values
	tempOf := func(v CardValue) float64 {
		for _, c := range v.Conditions {
			if c.Condition == "temp" {
				return c.Value
			}
		}
		return -1
	}
	if icbo[0].Parameter != "Icbo" || icbo[1].Parameter != "Icbo" ||
		tempOf(icbo[0]) != 85 || tempOf(icbo[1]) != 25 {
		t.Fatalf("одноимённые строки в порядке входа: %+v", icbo)
	}
}

// suiteVariantAttributes — атрибуты исполнений (план 03 §7/§10):
// карточка, канонический Skipped, замена набора исполнений вместе
// с атрибутами, валидация движком, фильтры attr. по вариантным значениям
// в пределах одного исполнения и проекция колонки attr.
func suiteVariantAttributes(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	variants := func() []VariantInput {
		return []VariantInput{
			{
				Label:    "24",
				Sections: []SectionInput{section("ratings", pvExact("Pnom", 0.125))},
				Attributes: []catalog.AttributeValue{
					attrText("functionalChar", "А"), attrText("package", "DIP"),
				},
			},
			{
				Label:    "28",
				Sections: []SectionInput{section("ratings", pvExact("Pnom", 0.25))},
				Attributes: []catalog.AttributeValue{
					attrText("functionalChar", "Б"),
				},
			},
		}
	}
	rec := func() DeviceInput {
		return DeviceInput{
			Name:       "СП3-33",
			Attributes: []catalog.AttributeValue{attrTexts("spec", "ОЖ0.467.093ТУ")},
		}
	}
	input := rec()
	vars := variants()
	input.Variants = &vars
	if out := mustUpsert(t, svc, input); out != OutcomeAdded {
		t.Fatalf("исход: %s", out)
	}

	// Повтор того же входа — Skipped (атрибуты исполнений входят
	// в каноническое сравнение состояний).
	if out := mustUpsert(t, svc, input); out != OutcomeSkipped {
		t.Fatalf("повтор: %s", out)
	}

	// Карточка: атрибуты исполнения в порядке каталога, атрибут записи
	// — на месте.
	card, found, err := svc.Get(ctx, domain.KindResistor, "СП3-33")
	if err != nil || !found {
		t.Fatalf("карточка: %v %v", found, err)
	}
	attrByCode := func(attrs []CardAttribute) map[string]string {
		out := make(map[string]string, len(attrs))
		for _, a := range attrs {
			out[a.Code] = *a.Text
		}
		return out
	}
	if len(card.Attributes) != 1 || card.Attributes[0].Code != "spec" {
		t.Fatalf("атрибуты записи: %+v", card.Attributes)
	}
	if len(card.Variants) != 2 {
		t.Fatalf("исполнения: %+v", card.Variants)
	}
	v24 := attrByCode(card.Variants[0].Attributes)
	if v24["functionalChar"] != "А" || v24["package"] != "DIP" {
		t.Fatalf("атрибуты исполнения 24: %+v", card.Variants[0].Attributes)
	}
	if v28 := attrByCode(card.Variants[1].Attributes); v28["functionalChar"] != "Б" {
		t.Fatalf("атрибуты исполнения 28: %+v", card.Variants[1].Attributes)
	}

	// Фильтр attr. по вариантному значению (у записи атрибута нет).
	page, err := svc.Search(ctx, SearchQuery{
		Kind:       domain.KindResistor,
		Attributes: []AttributeFilter{{Attribute: "functionalChar", Text: "Б"}},
	})
	if err != nil || page.Total != 1 || page.Items[0].Designation != "СП3-33" {
		t.Fatalf("фильтр по атрибуту исполнения: %v %d", err, page.Total)
	}
	// Фильтр по атрибуту записи.
	page, err = svc.Search(ctx, SearchQuery{
		Kind:       domain.KindResistor,
		Attributes: []AttributeFilter{{Attribute: "spec", Text: "ОЖ0.467.093ТУ"}},
	})
	if err != nil || page.Total != 1 {
		t.Fatalf("фильтр по атрибуту записи: %v %d", err, page.Total)
	}

	// Сочетание атрибутов одного исполнения — совпадение, разных — нет
	// (семантика одного исполнения, как у параметров).
	match := func(filters ...AttributeFilter) bool {
		t.Helper()
		page, err := svc.Search(ctx, SearchQuery{Kind: domain.KindResistor, Attributes: filters})
		if err != nil {
			t.Fatalf("фильтр: %v", err)
		}
		return page.Total == 1
	}
	if !match(AttributeFilter{Attribute: "functionalChar", Text: "А"},
		AttributeFilter{Attribute: "package", Text: "DIP"}) {
		t.Fatal("атрибуты одного исполнения не сопоставились")
	}
	if match(AttributeFilter{Attribute: "functionalChar", Text: "Б"},
		AttributeFilter{Attribute: "package", Text: "DIP"}) {
		t.Fatal("сочетание атрибутов разных исполнений сопоставилось")
	}

	// Проекция колонки attr: значения записи нет — различные значения
	// исполнений одной строкой в порядке исполнений.
	page, err = svc.Search(ctx, SearchQuery{
		Kind:   domain.KindResistor,
		Values: []ValueColumn{{Code: "functionalChar", Attr: true}},
	})
	if err != nil {
		t.Fatalf("проекция: %v", err)
	}
	if page.Total != 1 || len(page.Items[0].Values) != 1 ||
		page.Items[0].Values[0].Value.Text == nil ||
		*page.Items[0].Values[0].Value.Text != "А; Б" {
		t.Fatalf("колонка attr.functionalChar: %+v", page.Items[0].Values)
	}

	// Замена набора исполнений заменяет и атрибуты исполнений.
	changed := variants()
	changed[0].Attributes = []catalog.AttributeValue{attrText("functionalChar", "В")}
	if out := mustUpsert(t, svc, DeviceInput{Name: "СП3-33", Variants: &changed}); out != OutcomeUpdatedExisting {
		t.Fatalf("замена: %s", out)
	}
	card, _, _ = svc.Get(ctx, domain.KindResistor, "СП3-33")
	if v := attrByCode(card.Variants[0].Attributes); v["functionalChar"] != "В" || len(v) != 1 {
		t.Fatalf("атрибуты после замены: %+v", card.Variants[0].Attributes)
	}

	// Валидация движком: неизвестный атрибут и значение вне enum.
	bad := variants()
	bad[0].Attributes = []catalog.AttributeValue{attrText("noSuchAttr", "x")}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "СП3-33", Variants: &bad})
	wantDomainError(t, err, domain.CodeUnknownAttribute, "unknown attribute «noSuchAttr»")
	badEnum := variants()
	badEnum[0].Attributes = []catalog.AttributeValue{attrText("functionalChar", "К")}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "СП3-33", Variants: &badEnum})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"attribute «functionalChar»: value «К» is not among the allowed ones (antilogarithmic, linear, logarithmic, А, Б, В)")

	// Дубликат атрибута исполнения — ошибка формы входа.
	dup := variants()
	dup[0].Attributes = []catalog.AttributeValue{
		attrText("functionalChar", "А"), attrText("functionalChar", "Б"),
	}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "СП3-33", Variants: &dup})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"attribute «functionalChar» is set more than once")
}

// suiteVariantFilters — вариантные параметрические фильтры применяются
// в пределах одного исполнения (EXISTS по device_variants).
func suiteVariantFilters(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	mustUpsert(t, svc, DeviceInput{
		Name: "К50-35",
		Sections: []SectionInput{
			section("parameters", pvAtMost("Tolerance", 20), pvAtMost("DF", 0.15, cond("temp", 20))),
		},
		Variants: &[]VariantInput{
			{
				Label: "25 В",
				Sections: []SectionInput{
					section("parameters", pvExact("Vnom", 25), pvRange("Cnom", 47000000, 4700000000)),
					section("dimensions", pvExact("diameter", 10), pvExact("leadLength", 16), pvExact("massMax", 3)),
				},
			},
			{
				Label: "160 В",
				Sections: []SectionInput{
					section("parameters", pvExact("Vnom", 160), pvRange("Cnom", 1000000, 10000000)),
					section("dimensions", pvExact("diameter", 8), pvExact("leadLength", 12), pvExact("massMax", 1.5)),
				},
			},
		},
	})

	search := func(filters ...ParameterFilter) []string {
		t.Helper()
		page, err := svc.Search(ctx, SearchQuery{Kind: domain.KindCapacitor, Parameters: filters})
		if err != nil {
			t.Fatalf("search: %v", err)
		}
		out := make([]string, 0, len(page.Items))
		for _, it := range page.Items {
			out = append(out, it.Designation)
		}
		return out
	}

	// Vnom=25 и diameter ≤ 10 — один вариант (25 В) удовлетворяет обоим.
	got := search(
		ParameterFilter{Parameter: "Vnom", Exact: ptr(25.0)},
		ParameterFilter{Parameter: "diameter", Max: ptr(10.0)},
	)
	if !slices.Equal(got, []string{"К50-35"}) {
		t.Fatalf("Vnom=25, diameter≤10: %v", got)
	}
	// Vnom=25 и diameter ≤ 6: у 25 В диаметр 10, у 160 В — 8, но другой Vnom:
	// перекрёстные сочетания исполнений не сопоставляются.
	got = search(
		ParameterFilter{Parameter: "Vnom", Exact: ptr(25.0)},
		ParameterFilter{Parameter: "diameter", Max: ptr(6.0)},
	)
	if len(got) != 0 {
		t.Fatalf("Vnom=25, diameter≤6: %v (перекрёстное сочетание исполнений)", got)
	}
	// Данные типа в целом участвуют вместе с вариантом: Tolerance — тип, Vnom — вариант.
	got = search(
		ParameterFilter{Parameter: "Vnom", Exact: ptr(160.0)},
		ParameterFilter{Parameter: "Tolerance", Max: ptr(20.0)},
	)
	if !slices.Equal(got, []string{"К50-35"}) {
		t.Fatalf("Vnom=160 + Tolerance≤20: %v", got)
	}
}

// suiteAnalogs — направленные ссылки (D8): замена исходящих не затрагивает
// встречные, структурная валидация, блоки карточки.
func suiteAnalogs(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices
	seedTransistors(t, svc)

	mustUpsert(t, svc, DeviceInput{
		Name:    "КТ315Б",
		Analogs: &[]AnalogInput{{Designation: "BC547B", Note: "полный аналог"}},
	})
	a, _, _ := svc.Get(ctx, "transistor", "КТ315Б")
	b, _, _ := svc.Get(ctx, "transistor", "BC547B")
	if len(a.Analogs) != 1 || a.Analogs[0].Designation != "BC547B" ||
		a.Analogs[0].System != domain.SystemPro || a.Analogs[0].Note != "полный аналог" {
		t.Fatalf("исходящие: %+v", a.Analogs)
	}
	if len(b.Backlinks) != 1 || b.Backlinks[0].Designation != "КТ315Б" {
		t.Fatalf("встречные: %+v", b.Backlinks)
	}

	// Встречная ссылка B→A — самостоятельная string.
	mustUpsert(t, svc, DeviceInput{
		Name:    "BC547B",
		Analogs: &[]AnalogInput{{Designation: "КТ315Б", Note: "с ограничениями"}},
	})

	// Замена исходящих A (A→МП39): ссылка A→B исчезает, встречная B→A остаётся.
	mustUpsert(t, svc, DeviceInput{
		Name:    "КТ315Б",
		Analogs: &[]AnalogInput{{Designation: "МП39"}},
	})
	a, _, _ = svc.Get(ctx, "transistor", "КТ315Б")
	if len(a.Analogs) != 1 || a.Analogs[0].Designation != "МП39" {
		t.Fatalf("исходящие после замены: %+v", a.Analogs)
	}
	b, _, _ = svc.Get(ctx, "transistor", "BC547B")
	if len(b.Analogs) != 1 || b.Analogs[0].Designation != "КТ315Б" || b.Analogs[0].Note != "с ограничениями" {
		t.Fatalf("встречная ссылка B→A затронута: %+v", b.Analogs)
	}
	if len(b.Backlinks) != 0 {
		t.Fatalf("встречные B после замены A: %+v", b.Backlinks)
	}

	// Очистка исходящих.
	empty := []AnalogInput{}
	mustUpsert(t, svc, DeviceInput{Name: "КТ315Б", Analogs: &empty})
	a, _, _ = svc.Get(ctx, "transistor", "КТ315Б")
	if len(a.Analogs) != 0 {
		t.Fatalf("исходящие после очистки: %+v", a.Analogs)
	}

	// Структурная валидация: неизвестное обозначение, самоссылка, дубликат.
	mp39 := DeviceInput{
		Name:    "МП39",
		System:  domain.SystemOther,
		Kind:    domain.KindTransistor,
		Analogs: &[]AnalogInput{{Designation: "НЕТ123"}},
	}
	_, err := svc.Upsert(ctx, mp39)
	wantDomainError(t, err, domain.CodeUnknownAnalog, "analog «НЕТ123» not found in kind transistor")

	mp39.Analogs = &[]AnalogInput{{Designation: "мп39"}}
	_, err = svc.Upsert(ctx, mp39)
	wantDomainError(t, err, domain.CodeValidationFailed, "record «МП39» cannot be an analog of itself")

	mp39.Analogs = &[]AnalogInput{{Designation: "КТ315Б"}, {Designation: "кт315б"}}
	_, err = svc.Upsert(ctx, mp39)
	wantDomainError(t, err, domain.CodeValidationFailed, "analog «КТ315Б» is set more than once")

	// Аналог из другого класса не разрешается (в пределах класса).
	mp39.Analogs = &[]AnalogInput{{Designation: "К10-17Б"}}
	_, err = svc.Upsert(ctx, mp39)
	wantDomainError(t, err, domain.CodeUnknownAnalog, "analog «К10-17Б» not found in kind transistor")
}

// suiteSynonyms — исторические названия записи (план 03 §9): применение
// секции, карточка, find и поиск по синониму, идемпотентность, замена
// и очистка, структурная валидация (конфликты уникальности, годы).
func suiteSynonyms(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices
	mustUpsert(t, svc, DeviceInput{Name: "С5-16МВ"})

	synonyms := []SynonymInput{
		{Designation: "ПЭВР", Note: "обозначение до введения ГОСТ 3453-68", YearFrom: ptr(1960), YearTo: ptr(1968)},
		{Designation: "пэв "}, // канонизация входа
	}
	mustUpsert(t, svc, DeviceInput{Name: "С5-35", Synonyms: &synonyms})

	// Карточка несёт исторические названия в каноническом порядке
	// (по обозначению), с заметкой и годами.
	card, found, err := svc.Get(ctx, "resistor", "С5-35")
	if err != nil || !found {
		t.Fatalf("get: ok=%v err=%v", found, err)
	}
	if len(card.Synonyms) != 2 ||
		card.Synonyms[0].Designation != "ПЭВ" ||
		card.Synonyms[1].Designation != "ПЭВР" ||
		card.Synonyms[1].Note != "обозначение до введения ГОСТ 3453-68" ||
		card.Synonyms[1].YearFrom == nil || *card.Synonyms[1].YearFrom != 1960 ||
		card.Synonyms[1].YearTo == nil || *card.Synonyms[1].YearTo != 1968 {
		t.Fatalf("синонимы карточки: %+v", card.Synonyms)
	}

	// Повторное применение того же входа — Skipped (синонимы входят
	// в каноническое сравнение состояний).
	if out := mustUpsert(t, svc, DeviceInput{Name: "С5-35", Synonyms: &synonyms}); out != OutcomeSkipped {
		t.Fatalf("повторное применение: %s, ожидался Skipped", out)
	}

	// find разрешает синоним в запись-владельца и помечает попадание;
	// точное обозначение записи не помечается.
	res, err := svc.Find(ctx, "", "ПЭВ")
	if err != nil {
		t.Fatalf("find по синониму: %v", err)
	}
	if res.Found == nil || res.Found.Designation != "С5-35" || res.MatchedBySynonym != "ПЭВ" {
		t.Fatalf("find по синониму: found=%v matched=%q", res.Found, res.MatchedBySynonym)
	}
	res, err = svc.Find(ctx, "", "С5-35")
	if err != nil || res.Found == nil || res.MatchedBySynonym != "" {
		t.Fatalf("find по точному ключу: err=%v found=%v matched=%q", err, res.Found, res.MatchedBySynonym)
	}

	// Поиск по подстроке находит запись по синониму.
	page, err := svc.Search(ctx, SearchQuery{Kind: domain.KindResistor, Query: "ПЭВ"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].Designation != "С5-35" {
		t.Fatalf("search по синониму: total=%d items=%+v", page.Total, page.Items)
	}

	// Замена целиком и очистка ([]).
	mustUpsert(t, svc, DeviceInput{Name: "С5-35", Synonyms: &[]SynonymInput{{Designation: "ПЭВ"}}})
	card, _, _ = svc.Get(ctx, "resistor", "С5-35")
	if len(card.Synonyms) != 1 || card.Synonyms[0].Designation != "ПЭВ" {
		t.Fatalf("после замены: %+v", card.Synonyms)
	}
	empty := []SynonymInput{}
	mustUpsert(t, svc, DeviceInput{Name: "С5-35", Synonyms: &empty})
	card, _, _ = svc.Get(ctx, "resistor", "С5-35")
	if len(card.Synonyms) != 0 {
		t.Fatalf("после очистки: %+v", card.Synonyms)
	}
	// Секция не задана — не меняется.
	mustUpsert(t, svc, DeviceInput{Name: "С5-35", Attributes: []catalog.AttributeValue{attrText("technology", "проволочные")}})
	card, _, _ = svc.Get(ctx, "resistor", "С5-35")
	if len(card.Synonyms) != 0 {
		t.Fatalf("секция не задана, синонимы изменились: %+v", card.Synonyms)
	}

	mustUpsert(t, svc, DeviceInput{Name: "С5-35", Synonyms: &[]SynonymInput{{Designation: "ПЭВ"}}})

	// Структурная валидация: синоним — обозначение существующей записи.
	bad := DeviceInput{Name: "С5-35", Synonyms: &[]SynonymInput{{Designation: "С5-16МВ"}}}
	_, err = svc.Upsert(ctx, bad)
	wantDomainError(t, err, domain.CodeValidationFailed,
		"synonym «С5-16МВ» matches the designation of an existing record in kind resistor")

	// Синоним уже принадлежит другой записи.
	mustUpsert(t, svc, DeviceInput{Name: "С5-16МВ", Synonyms: &[]SynonymInput{{Designation: "МЛТ"}}})
	_, err = svc.Upsert(ctx, DeviceInput{Name: "С5-35", Synonyms: &[]SynonymInput{{Designation: "МЛТ"}}})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"synonym «МЛТ» is already assigned to record «С5-16МВ»")

	// Дубликат в секции и самоссылка.
	_, err = svc.Upsert(ctx, DeviceInput{Name: "С5-35", Synonyms: &[]SynonymInput{{Designation: "ВС"}, {Designation: "вс"}}})
	wantDomainError(t, err, domain.CodeValidationFailed, "synonym «ВС» is set more than once")
	_, err = svc.Upsert(ctx, DeviceInput{Name: "С5-35", Synonyms: &[]SynonymInput{{Designation: "с5-35"}}})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"synonym «С5-35» matches the designation of the record itself")

	// Годы: порядок и границы (те же, что у правила year_range).
	_, err = svc.Upsert(ctx, DeviceInput{Name: "С5-35",
		Synonyms: &[]SynonymInput{{Designation: "ВС", YearFrom: ptr(1970), YearTo: ptr(1968)}}})
	wantDomainError(t, err, domain.CodeValidationFailed, "synonym «ВС»: yearFrom must precede yearTo")
	_, err = svc.Upsert(ctx, DeviceInput{Name: "С5-35", Synonyms: &[]SynonymInput{{Designation: "ВС", YearFrom: ptr(1930)}}})
	wantDomainError(t, err, domain.CodeValidationFailed, "synonym «ВС»: years must be within 1949–2100")

	// Создание записи с обозначением, занятым синонимом другой записи,
	// отвергается — синоним не может оказаться в тени точного ключа.
	_, err = svc.Upsert(ctx, DeviceInput{Name: "ПЭВ", System: domain.SystemOther, Kind: domain.KindResistor})
	wantDomainError(t, err, domain.CodeAlreadyExists,
		"designation «ПЭВ» is taken by a synonym of record «С5-35»")

	// Контракт PendingDesignations для DryRun: последовательная симуляция
	// прогона — созданные записи и заявки синонимов видны проверкам
	// последующих записей без записи в БД.
	claims := PendingDesignations{
		Created: func(kind domain.Kind, designation string) bool {
			return kind == domain.KindResistor && designation == "ВС"
		},
		Synonym: func(kind domain.Kind, designation string) (string, bool) {
			if kind == domain.KindResistor && designation == "УЛМ" {
				return "С5-35", true
			}
			return "", false
		},
	}
	_, err = svc.DryRun(ctx, DeviceInput{Name: "С5-37В",
		Synonyms: &[]SynonymInput{{Designation: "ВС"}, {Designation: "УЛМ"}}}, nil, claims)
	wantDomainError(t, err, domain.CodeValidationFailed,
		"synonym «ВС» matches the designation of an existing record in kind resistor")
	_, err = svc.DryRun(ctx, DeviceInput{Name: "С5-37В",
		Synonyms: &[]SynonymInput{{Designation: "УЛМ"}}}, nil, claims)
	wantDomainError(t, err, domain.CodeValidationFailed,
		"synonym «УЛМ» is already assigned to record «С5-35»")
	_, err = svc.DryRun(ctx, DeviceInput{
		Name: "УЛМ", System: domain.SystemOther, Kind: domain.KindResistor}, nil, claims)
	wantDomainError(t, err, domain.CodeAlreadyExists,
		"designation «УЛМ» is taken by a synonym of record «С5-35»")
	// Своя заявка при замене допустима (повторное применение записи).
	own := PendingDesignations{
		Synonym: func(kind domain.Kind, designation string) (string, bool) {
			if kind == domain.KindResistor && designation == "ПЭВ" {
				return "С5-35", true
			}
			return "", false
		},
	}
	if out, err := svc.DryRun(ctx, DeviceInput{Name: "С5-35",
		Synonyms: &[]SynonymInput{{Designation: "ПЭВ"}}}, nil, own); err != nil || out != OutcomeSkipped {
		t.Fatalf("своя заявка: %v %v", out, err)
	}
}

// suiteFind — точное совпадение, раздельность равнозначных записей и
// подсказка по материалу.
func suiteFind(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	// Только «2Т312»: точного «КТ312» нет — подсказка равнозначной записи.
	mustUpsert(t, svc, DeviceInput{
		Name:       "2Т312",
		Attributes: []catalog.AttributeValue{attrText("structure", "npn")},
		Sections: []SectionInput{
			section("parameters", pvRange("hfe", 50, 280, cond("Vce", 5), cond("Ic", 10))),
		},
	})
	res, err := svc.Find(ctx, "", "КТ312")
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if res.Found != nil {
		t.Fatalf("точное совпадение не ожидалось: %+v", res.Found.Designation)
	}
	if res.Suggestion == nil || res.Suggestion.Designation != "2Т312" || res.Suggestion.Kind != domain.KindTransistor {
		t.Fatalf("подсказка: %+v", res.Suggestion)
	}

	// «КТ312» появляется — раздельные записи, точное совпадение побеждает.
	mustUpsert(t, svc, DeviceInput{
		Name:       "КТ312",
		Attributes: []catalog.AttributeValue{attrText("structure", "npn")},
	})
	res, err = svc.Find(ctx, "", "КТ312")
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if res.Found == nil || res.Found.Designation != "КТ312" || res.Suggestion != nil {
		t.Fatalf("find после добавления: found=%v suggestion=%v", res.Found, res.Suggestion)
	}
	if got, ok, _ := svc.Get(ctx, "transistor", "2Т312"); !ok || got.Designation != "2Т312" {
		t.Fatalf("раздельность записей: ok=%v", ok)
	}

	// Подсказки нет у систем без пар символов материала.
	mustUpsert(t, svc, DeviceInput{
		Name: "2N2222A",
		Sections: []SectionInput{
			section("parameters", pvRange("hfe", 100, 300, cond("Vce", 10), cond("Ic", 10))),
		},
	})
	res, err = svc.Find(ctx, "", "2N2222A")
	if err != nil || res.Found == nil {
		t.Fatalf("find jedec: err=%v found=%v", err, res.Found)
	}
}

// suiteTypeGroup — группа типа (производное поле base, план 03 §2.6):
// хранение, карточка с мини-матрицей различий, фильтр поиска, записи
// other (тип по series/dev_number), подсказка find соседом по типу
// и запрет явного задания base.
func suiteTypeGroup(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices
	seedTransistors(t, svc)

	// Сосед по типу: отличия VceoMax, прочие данные те же.
	mustUpsert(t, svc, DeviceInput{
		Name: "КТ315Г",
		Sections: []SectionInput{
			section("parameters",
				pvRange("hfe", 50, 350, cond("Vce", 10), cond("Ic", 1)),
				pvAtMost("Icbo", 0.5, cond("Vcb", 10), cond("temp", 25))),
			section("ratings", pvExact("VceoMax", 35), pvRange("Temp", -60, 100)),
		},
	})

	// Поле base — в карточке (продукт разбора).
	card, ok, err := svc.Get(ctx, "transistor", "КТ315Б")
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if f, has := card.FieldByName(domain.FieldBase); !has || f.Text != "КТ315" {
		t.Fatalf("поле base: %+v", f)
	}

	// Группа типа: сосед и мини-матрица различий (только VceoMax;
	// совпадающий hfe в матрицу не входит).
	if card.TypeGroup == nil {
		t.Fatal("группа типа отсутствует")
	}
	tg := card.TypeGroup
	if tg.Base != "КТ315" || len(tg.Siblings) != 1 ||
		tg.Siblings[0].Designation != "КТ315Г" || tg.Siblings[0].System != domain.SystemGost {
		t.Fatalf("соседние записи: %+v", tg)
	}
	if len(tg.Diffs) != 1 || tg.Diffs[0].Parameter != "VceoMax" || len(tg.Diffs[0].Values) != 2 {
		t.Fatalf("различия: %+v", tg.Diffs)
	}
	if v := tg.Diffs[0].Values; v[0].Designation != "КТ315Б" || *v[0].Value.Exact != 20 ||
		v[1].Designation != "КТ315Г" || *v[1].Value.Exact != 35 {
		t.Fatalf("матрица VceoMax: %+v", v)
	}

	// Фильтр поиска по типу.
	page, err := svc.Search(ctx, SearchQuery{
		Kind:   domain.KindTransistor,
		Fields: []FieldFilter{{Field: domain.FieldBase, Text: "КТ315"}},
	})
	if err != nil {
		t.Fatalf("поиск по типу: %v", err)
	}
	names := make([]string, 0, len(page.Items))
	for _, it := range page.Items {
		names = append(names, it.Designation)
	}
	if !slices.Equal(names, []string{"КТ315Б", "КТ315Г"}) {
		t.Fatalf("поиск по типу: %v", names)
	}

	// Записи other: тип — series + dev_number (МП41); запись без соседей
	// типа — без блока.
	mp41 := []domain.Field{
		domain.TextField("series", "МП"),
		domain.NumField("dev_number", 41),
		domain.TextField("letters", "А"),
	}
	mustUpsert(t, svc, DeviceInput{
		Name: "МП41А", System: domain.SystemOther, Kind: domain.KindTransistor, Fields: &mp41,
	})
	mp41b := []domain.Field{
		domain.TextField("series", "МП"),
		domain.NumField("dev_number", 41),
		domain.TextField("letters", "Б"),
	}
	mustUpsert(t, svc, DeviceInput{
		Name: "МП41Б", System: domain.SystemOther, Kind: domain.KindTransistor, Fields: &mp41b,
	})
	other, ok, err := svc.Get(ctx, "transistor", "МП41А")
	if err != nil || !ok {
		t.Fatalf("get МП41А: ok=%v err=%v", ok, err)
	}
	if f, has := other.FieldByName(domain.FieldBase); !has || f.Text != "МП41" {
		t.Fatalf("тип записи other: %+v", f)
	}
	if other.TypeGroup == nil || len(other.TypeGroup.Siblings) != 1 ||
		other.TypeGroup.Siblings[0].Designation != "МП41Б" {
		t.Fatalf("группа типа other: %+v", other.TypeGroup)
	}
	mp39, _, _ := svc.Get(ctx, "transistor", "МП39")
	if f, has := mp39.FieldByName(domain.FieldBase); !has || f.Text != "МП39" {
		t.Fatalf("тип МП39: %+v", f)
	}
	if mp39.TypeGroup != nil {
		t.Fatalf("группа типа МП39 без соседей: %+v", mp39.TypeGroup)
	}

	// Подсказка find соседом по типу: буква А не найдена, тип существует.
	res, err := svc.Find(ctx, "", "КТ315А")
	if err != nil {
		t.Fatalf("find КТ315А: %v", err)
	}
	if res.Found != nil || res.Suggestion != nil ||
		res.TypeSuggestion == nil || res.TypeSuggestion.Designation != "КТ315Б" {
		t.Fatalf("подсказка по типу: found=%v suggestion=%v type=%+v",
			res.Found, res.Suggestion, res.TypeSuggestion)
	}

	// Изменение series/dev_number у other-записи пересчитывает base:
	// МП41А с dev 42 уходит из группы МП41 (группа осталась у МП41Б).
	dev42 := []domain.Field{
		domain.TextField("series", "МП"),
		domain.NumField("dev_number", 42),
		domain.TextField("letters", "А"),
	}
	mustUpsert(t, svc, DeviceInput{
		Name: "МП41А", System: domain.SystemOther, Kind: domain.KindTransistor, Fields: &dev42,
	})
	moved, ok, err := svc.Get(ctx, "transistor", "МП41А")
	if err != nil || !ok {
		t.Fatalf("get МП41А после переноса: ok=%v err=%v", ok, err)
	}
	if f, has := moved.FieldByName(domain.FieldBase); !has || f.Text != "МП42" {
		t.Fatalf("base после переноса: %+v", f)
	}
	if moved.TypeGroup != nil {
		t.Fatalf("группа типа после переноса: %+v", moved.TypeGroup)
	}
	page, err = svc.Search(ctx, SearchQuery{
		Kind:   domain.KindTransistor,
		Fields: []FieldFilter{{Field: domain.FieldBase, Text: "МП41"}},
	})
	if err != nil {
		t.Fatalf("поиск МП41 после переноса: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].Designation != "МП41Б" {
		t.Fatalf("группа МП41 после переноса: %+v", page.Items)
	}

	// base производно — явное задание в секции fields запрещено.
	baseFields := []domain.Field{domain.TextField(domain.FieldBase, "КТ315")}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "КТ315Д", Fields: &baseFields})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"field «base» is the derived base designation (type) of the record and cannot be set explicitly")
}

// suiteGetByIDs — пакетная выборка карточек по списку id: порядок
// результата — по порядку входа, отсутствующие записи пропускаются,
// карточка эквивалентна одиночному Get.
func suiteGetByIDs(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices
	seedTransistors(t, svc)

	page, err := svc.Search(ctx, SearchQuery{Kind: domain.KindTransistor, Limit: 200})
	if err != nil {
		t.Fatalf("поиск: %v", err)
	}
	if len(page.Items) < 3 {
		t.Fatalf("записей в поиске: %d, ожидалось не меньше 3", len(page.Items))
	}
	ids := make([]int64, len(page.Items))
	for i, item := range page.Items {
		ids[i] = item.ID
	}

	// Вход — обратный порядок с несуществующим id в середине: результат
	// следует порядку входа и пропускает отсутствующие записи.
	input := make([]int64, 0, len(ids)+1)
	for i := len(ids) - 1; i >= 0; i-- {
		input = append(input, ids[i])
		if i == len(ids)/2 {
			input = append(input, 1<<40)
		}
	}
	cards, err := svc.GetByIDs(ctx, input)
	if err != nil {
		t.Fatalf("get by ids: %v", err)
	}
	if len(cards) != len(page.Items) {
		t.Fatalf("карточек: %d, ожидалось %d", len(cards), len(page.Items))
	}
	for i, card := range cards {
		want := page.Items[len(page.Items)-1-i]
		if card.ID != want.ID || card.Designation != want.Designation {
			t.Fatalf("карточка %d: %s (id %d), ожидалась %s (id %d)",
				i, card.Designation, card.ID, want.Designation, want.ID)
		}
	}

	// Карточка пакетной выборки эквивалентна одиночной (поля, группы,
	// атрибуты, производители).
	single, ok, err := svc.Get(ctx, domain.KindTransistor, page.Items[0].Designation)
	if err != nil || !ok {
		t.Fatalf("get %s: ok=%v err=%v", page.Items[0].Designation, ok, err)
	}
	if !reflect.DeepEqual(cards[len(cards)-1], single) {
		t.Fatalf("пакетная карточка %s отличается от одиночной:\n%+v\n%+v",
			single.Designation, cards[len(cards)-1], single)
	}

	if cards, err = svc.GetByIDs(ctx, nil); err != nil || len(cards) != 0 {
		t.Fatalf("пустой список: карточек %d (err %v), ожидалось 0", len(cards), err)
	}
	if cards, err = svc.GetByIDs(ctx, []int64{1 << 40}); err != nil || len(cards) != 0 {
		t.Fatalf("несуществующий id: карточек %d (err %v), ожидалось 0", len(cards), err)
	}

	// Повторяющийся id входа — карточка одна, без удвоенных секций
	// (дочерние таблицы — значения, атрибуты, производители — по одному
	// набору на запись).
	dup := []int64{ids[0], ids[1], ids[0], ids[1], ids[0]}
	cards, err = svc.GetByIDs(ctx, dup)
	if err != nil {
		t.Fatalf("повторяющиеся id: %v", err)
	}
	if len(cards) != 2 || cards[0].ID != ids[0] || cards[1].ID != ids[1] {
		t.Fatalf("повторяющиеся id: карточки %+v, ожидались записи %d, %d без повторов",
			cards, ids[0], ids[1])
	}
	dupSingle, ok, err := svc.GetByID(ctx, ids[0])
	if err != nil || !ok {
		t.Fatalf("get by id %d: ok=%v err=%v", ids[0], ok, err)
	}
	if !reflect.DeepEqual(cards[0], dupSingle) {
		t.Fatalf("карточка с повторяющимся id отличается от одиночной:\n%+v\n%+v", cards[0], dupSingle)
	}
}

// suiteSources — реестр источников (CC-17): страница с поиском,
// пакетное чтение по кодам, чтение по коду, удаление с отказом
// на связанные источники; ListSources (экспорт) не меняется.
func suiteSources(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	src := app.Services().Sources
	snap, err := app.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	defs := []SourceInput{
		{Code: "ba8082", Title: "Полупроводниковые приборы", Type: "handbook",
			Year: ptr(1981), Authors: []string{"А. В. Баюков"}},
		{Code: "gost10862", Title: "ГОСТ 10862 обозначения", Type: "standard"},
		{Code: "ti_2n3904", Title: "2N3904 datasheet", Type: "datasheet",
			URLs: []string{"https://example.com/2n3904"}},
	}
	applied, err := src.Apply(ctx, defs, snap)
	if err != nil || !applied {
		t.Fatalf("apply: applied=%v err=%v", applied, err)
	}
	_, dataBefore, _ := app.Revisions(ctx)
	applied, err = src.Apply(ctx, defs, snap)
	if err != nil || applied {
		t.Fatalf("повторное apply: applied=%v err=%v (идемпотентность)", applied, err)
	}
	if _, dataAfter, _ := app.Revisions(ctx); dataAfter != dataBefore {
		t.Fatalf("повторное apply двигает ревизию: %d → %d", dataBefore, dataAfter)
	}

	// Страница: порядок по коду, total, пагинация, поиск по коду
	// и названию (латиница — регистронезависимо в обеих СУБД;
	// кириллица — точный регистр — общий знаменатель диалектов).
	page, err := src.Page(ctx, SourcesQuery{Limit: 2})
	if err != nil || page.Total != 3 || len(page.Items) != 2 ||
		page.Items[0].Code != "ba8082" || page.Items[1].Code != "gost10862" ||
		page.Limit != 2 || page.Offset != 0 {
		t.Fatalf("страница 1: %+v err=%v", page, err)
	}
	page, err = src.Page(ctx, SourcesQuery{Limit: 2, Offset: 2})
	if err != nil || len(page.Items) != 1 || page.Items[0].Code != "ti_2n3904" {
		t.Fatalf("страница 2: %+v err=%v", page, err)
	}
	for _, q := range []string{"datasheet", "DATASHEET", "ti_"} {
		page, err = src.Page(ctx, SourcesQuery{Q: q, Limit: SourcesLimitMax})
		if err != nil || page.Total != 1 || len(page.Items) != 1 ||
			page.Items[0].Code != "ti_2n3904" {
			t.Fatalf("поиск %q: %+v err=%v", q, page, err)
		}
	}
	page, err = src.Page(ctx, SourcesQuery{Q: "Полупроводниковые", Limit: SourcesLimitMax})
	if err != nil || page.Total != 1 || page.Items[0].Code != "ba8082" {
		t.Fatalf("поиск по кириллическому названию: %+v err=%v", page, err)
	}
	// Экранирование подстановки LIKE: запрос с % — литерал.
	page, err = src.Page(ctx, SourcesQuery{Q: "100%", Limit: SourcesLimitMax})
	if err != nil || page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("поиск с %%: %+v err=%v", page, err)
	}

	// Валидация пагинации — тот же контракт, что у REST.
	_, err = src.Page(ctx, SourcesQuery{Limit: 0})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"parameter limit: an integer from 1 to 200 is expected")
	_, err = src.Page(ctx, SourcesQuery{Limit: SourcesLimitMax + 1})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"parameter limit: an integer from 1 to 200 is expected")
	_, err = src.Page(ctx, SourcesQuery{Limit: 1, Offset: -1})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"parameter offset: a non-negative integer is expected")

	// Пакет по кодам: порядок входа, дырки, повторы; потолок пакета.
	byCodes, err := src.ByCodes(ctx, []string{"ti_2n3904", "nope", "ba8082", "ti_2n3904"})
	if err != nil || len(byCodes) != 2 ||
		byCodes[0].Code != "ti_2n3904" || byCodes[1].Code != "ba8082" ||
		byCodes[0].URLs[0] != "https://example.com/2n3904" {
		t.Fatalf("by codes: %+v err=%v", byCodes, err)
	}
	big := make([]string, SourcesCodesMax+1)
	for i := range big {
		big[i] = "code"
	}
	_, err = src.ByCodes(ctx, big)
	wantDomainError(t, err, domain.CodeValidationFailed,
		"source codes: no more than 200 values are allowed")

	// Чтение по коду.
	def, err := src.GetByCode(ctx, "gost10862")
	if err != nil || def == nil || def.Title != "ГОСТ 10862 обозначения" {
		t.Fatalf("get by code: %+v err=%v", def, err)
	}
	if def, err = src.GetByCode(ctx, "nope"); err != nil || def != nil {
		t.Fatalf("get by code (неизвестный): %+v err=%v", def, err)
	}

	// Удаление: связанный — source_in_use, сирота — удаляется с
	// инкрементом ревизии, неизвестный — false без ошибки.
	mustUpsert(t, app.Services().Devices, DeviceInput{
		Name:    "КТ315Б",
		Sources: &[]SourceRefInput{{Code: "ba8082", Note: "таблица 2"}},
	})
	_, err = src.Delete(ctx, "ba8082")
	wantDomainError(t, err, domain.CodeSourceInUse,
		"source «ba8082» is referenced by records (remove the links first)")
	_, dataBefore, _ = app.Revisions(ctx)
	deleted, derr := src.Delete(ctx, "gost10862")
	if derr != nil || !deleted {
		t.Fatalf("удаление сироты: deleted=%v err=%v", deleted, derr)
	}
	if _, dataAfter, _ := app.Revisions(ctx); dataAfter == dataBefore {
		t.Fatalf("удаление не двигает ревизию: %d", dataAfter)
	}
	if deleted, derr := src.Delete(ctx, "gost10862"); derr != nil || deleted {
		t.Fatalf("повторное удаление: deleted=%v err=%v", deleted, derr)
	}
	if def, derr := src.GetByCode(ctx, "gost10862"); derr != nil || def != nil {
		t.Fatalf("удалённый источник читается: %+v err=%v", def, derr)
	}

	// ListSources — по-прежнему полный реестр (формат экспорта).
	all, err := src.ListSources(ctx)
	if err != nil || len(all) != 2 || all[0].Code != "ba8082" || all[1].Code != "ti_2n3904" {
		t.Fatalf("list sources: %+v err=%v", all, err)
	}
}

// suiteSearch — подstring, фильтры полей/атрибутов/параметров, сортировка,
// пагинация.
func suiteSearch(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices
	seedTransistors(t, svc)
	mustUpsert(t, svc, DeviceInput{
		Name: "К10-17Б",
		Sections: []SectionInput{
			section("parameters",
				pvRange("Cnom", 22, 1000000), pvText("TCC", "Н30"), pvExact("Vnom", 25)),
			section("dimensions",
				pvExact("massMax", 1), pvExact("length", 6), pvExact("width", 4), pvExact("height", 5)),
		},
	})

	designations := func(page SearchPage) []string {
		out := make([]string, 0, len(page.Items))
		for _, it := range page.Items {
			out = append(out, it.Designation)
		}
		return out
	}

	// Неизвестные операция фильтра, поле и ключ сортировки отвергаются
	// сервисом (единая точка входа — валидация не только в транспорте).
	for _, q := range []SearchQuery{
		{Fields: []FieldFilter{{Field: "material", Num: 1, HasNum: true, Op: "lt"}}},
		{Fields: []FieldFilter{{Field: "nosuchfield", Text: "x"}}},
		{Attributes: []AttributeFilter{{Attribute: "description", Op: "gt", Num: 1, HasNum: true}}},
		{Sort: []SortField{{Key: "nosuchkey"}}},
	} {
		if _, err := svc.Search(ctx, q); err == nil {
			t.Fatalf("запрос %+v должен был быть отвергнут", q)
		}
	}

	// Подstring обозначения (канонический регистр ввода не важен).
	page, err := svc.Search(ctx, SearchQuery{Query: "кт3"})
	if err != nil || !slices.Equal(designations(page), []string{"КТ315Б"}) {
		t.Fatalf("подstring: %v err=%v", designations(page), err)
	}

	// Фильтр полей: материал — сквозной между gost и pro.
	page, err = svc.Search(ctx, SearchQuery{
		Kind:   domain.KindTransistor,
		Fields: []FieldFilter{{Field: "material", Text: "si"}},
	})
	if err != nil {
		t.Fatalf("material: %v", err)
	}
	if !slices.Equal(designations(page), []string{"BC547B", "КТ315Б"}) {
		t.Fatalf("material=si: %v", designations(page))
	}

	// Числовой фильтр поля.
	page, err = svc.Search(ctx, SearchQuery{
		Kind:   domain.KindTransistor,
		Fields: []FieldFilter{{Field: "dev_number", Num: 315, HasNum: true, Op: OpEq}},
	})
	if err != nil || !slices.Equal(designations(page), []string{"КТ315Б"}) {
		t.Fatalf("dev_number=315: %v err=%v", designations(page), err)
	}

	// Attributes: текстовый и numberвой.
	page, err = svc.Search(ctx, SearchQuery{
		Kind:       domain.KindTransistor,
		Attributes: []AttributeFilter{{Attribute: "structure", Text: "npn"}},
	})
	if err != nil || !slices.Equal(designations(page), []string{"BC547B", "КТ315Б"}) {
		t.Fatalf("structure=npn: %v err=%v", designations(page), err)
	}
	page, err = svc.Search(ctx, SearchQuery{
		Kind:       domain.KindTransistor,
		Attributes: []AttributeFilter{{Attribute: "yearFrom", Num: 1990, HasNum: true, Op: OpGte}},
	})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("yearFrom≥1990: %v err=%v", designations(page), err)
	}

	// Parameters: границы по гарантированному значению (нижняя граница
	// диапазона / точное значение) и точные значения.
	page, err = svc.Search(ctx, SearchQuery{
		Kind:       domain.KindTransistor,
		Parameters: []ParameterFilter{{Parameter: "hfe", Min: ptr(50.0)}},
	})
	if err != nil || !slices.Equal(designations(page), []string{"BC547B", "КТ315Б"}) {
		t.Fatalf("hfe≥50: %v err=%v", designations(page), err)
	}
	page, err = svc.Search(ctx, SearchQuery{
		Kind:       domain.KindTransistor,
		Parameters: []ParameterFilter{{Parameter: "hfe", Min: ptr(300.0)}},
	})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("hfe≥300 (гарантированная граница): %v err=%v", designations(page), err)
	}
	page, err = svc.Search(ctx, SearchQuery{
		Kind: domain.KindCapacitor,
		Parameters: []ParameterFilter{
			{Parameter: "Vnom", Exact: ptr(25.0)},
			{Parameter: "TCC", Text: "Н30"},
		},
	})
	if err != nil || !slices.Equal(designations(page), []string{"К10-17Б"}) {
		t.Fatalf("Vnom=25, TCC=Н30: %v err=%v", designations(page), err)
	}

	// Фильтр по набору id: пересечение с прочими фильтрами, дырки —
	// отсутствие строки; без сортировки — порядок передачи id.
	all, err := svc.Search(ctx, SearchQuery{Limit: 200})
	if err != nil || len(all.Items) != 4 {
		t.Fatalf("все: %d err=%v", len(all.Items), err)
	}
	// Порядок по умолчанию (kind, designation): К10-17Б, BC547B, КТ315Б, МП39.
	k10, bc, kt, mp := all.Items[0], all.Items[1], all.Items[2], all.Items[3]
	if k10.Designation != "К10-17Б" || bc.Designation != "BC547B" ||
		kt.Designation != "КТ315Б" || mp.Designation != "МП39" {
		t.Fatalf("порядок по умолчанию: %v", designations(all))
	}
	page, err = svc.Search(ctx, SearchQuery{IDs: []int64{mp.ID, k10.ID, 1 << 40, bc.ID}})
	if err != nil || !slices.Equal(designations(page), []string{"МП39", "К10-17Б", "BC547B"}) {
		t.Fatalf("набор id: %v err=%v", designations(page), err)
	}
	if page.Total != 3 {
		t.Fatalf("total по набору id: %d, ожидался 3", page.Total)
	}
	// Пересечение с прочими фильтрами: класс отсекает МП39 и К10-17Б.
	page, err = svc.Search(ctx, SearchQuery{
		Kind: domain.KindCapacitor,
		IDs:  []int64{mp.ID, k10.ID, kt.ID},
	})
	if err != nil || !slices.Equal(designations(page), []string{"К10-17Б"}) {
		t.Fatalf("набор id ∩ kind: %v err=%v", designations(page), err)
	}
	// Явная сортировка отменяет порядок передачи id.
	page, err = svc.Search(ctx, SearchQuery{
		IDs:  []int64{mp.ID, bc.ID},
		Sort: []SortField{{Key: "designation"}},
	})
	if err != nil || !slices.Equal(designations(page), []string{"BC547B", "МП39"}) {
		t.Fatalf("набор id + sort: %v err=%v", designations(page), err)
	}
	// Пустая страница по набору id: total добирается fallback-запросом
	// COUNT того же фильтра (окно COUNT(*) OVER() пустую страницу не даёт)
	// — offset за концом выдачи и полный отсев другим фильтром.
	page, err = svc.Search(ctx, SearchQuery{IDs: []int64{bc.ID, kt.ID}, Offset: 2})
	if err != nil || len(page.Items) != 0 || page.Total != 2 {
		t.Fatalf("id + offset за концом: %v total=%d err=%v",
			designations(page), page.Total, err)
	}
	page, err = svc.Search(ctx, SearchQuery{
		Kind: domain.KindDiode,
		IDs:  []int64{bc.ID, kt.ID, mp.ID},
	})
	if err != nil || len(page.Items) != 0 || page.Total != 0 {
		t.Fatalf("id ∩ пустой класс: %v total=%d err=%v",
			designations(page), page.Total, err)
	}

	// Сортировка обозначения по убыванию + финальный (kind, designation).
	asc, err := svc.Search(ctx, SearchQuery{Sort: []SortField{{Key: "designation"}}})
	if err != nil {
		t.Fatalf("sort asc: %v", err)
	}
	desc, err := svc.Search(ctx, SearchQuery{Sort: []SortField{{Key: "designation", Desc: true}}})
	if err != nil {
		t.Fatalf("sort desc: %v", err)
	}
	if len(asc.Items) != len(desc.Items) || len(asc.Items) == 0 {
		t.Fatalf("сортировка: %d / %d", len(asc.Items), len(desc.Items))
	}
	for i := range asc.Items {
		if asc.Items[i].Designation != desc.Items[len(desc.Items)-1-i].Designation {
			t.Fatalf("сортировка не симметрична: %v vs %v", designations(asc), designations(desc))
		}
	}

	// Пагинация и total.
	all, err = svc.Search(ctx, SearchQuery{})
	if err != nil {
		t.Fatalf("все: %v", err)
	}
	if all.Total != 4 || len(all.Items) != 4 {
		t.Fatalf("total=%d items=%d", all.Total, len(all.Items))
	}
	page, err = svc.Search(ctx, SearchQuery{Limit: 2, Offset: 2})
	if err != nil || len(page.Items) != 2 || page.Total != 4 ||
		page.Items[0].Designation != all.Items[2].Designation {
		t.Fatalf("пагинация: %+v err=%v", designations(page), err)
	}
	// limit ≤ 200: ограничение сверху.
	page, err = svc.Search(ctx, SearchQuery{Limit: 100000})
	if err != nil || page.Limit != SearchLimitMax {
		t.Fatalf("clamp limit: %d err=%v", page.Limit, err)
	}

	// Система обозначений как фильтр.
	page, err = svc.Search(ctx, SearchQuery{System: domain.SystemOther})
	if err != nil || !slices.Equal(designations(page), []string{"МП39"}) {
		t.Fatalf("system=other: %v err=%v", designations(page), err)
	}

	// Явное поле серии записи other — сквозной текстовый фильтр.
	page, err = svc.Search(ctx, SearchQuery{
		Kind:   domain.KindTransistor,
		Fields: []FieldFilter{{Field: "series", Text: "МП"}},
	})
	if err != nil || !slices.Equal(designations(page), []string{"МП39"}) {
		t.Fatalf("series=МП: %v err=%v", designations(page), err)
	}

	// Count.
	if n, _ := svc.Count(ctx, nil); n != 4 {
		t.Fatalf("count all: %d", n)
	}
	k := domain.KindTransistor
	if n, _ := svc.Count(ctx, &k); n != 3 {
		t.Fatalf("count transistors: %d", n)
	}

	// Мультивыбор словарного поля: набор Texts — семантика ИЛИ
	// внутри одного фильтра; запись без поля набором не накрывается
	// (пересечение с kind пусто — как у одиночного фильтра).
	mustUpsert(t, svc, DeviceInput{Name: "ГТ109Г"})
	page, err = svc.Search(ctx, SearchQuery{
		Kind:   domain.KindTransistor,
		Fields: []FieldFilter{{Field: "material", Texts: []string{"ge", "si"}}},
	})
	if err != nil || !slices.Equal(designations(page), []string{"BC547B", "ГТ109Г", "КТ315Б"}) {
		t.Fatalf("material=ge|si: %v err=%v", designations(page), err)
	}
	page, err = svc.Search(ctx, SearchQuery{
		Kind:   domain.KindCapacitor,
		Fields: []FieldFilter{{Field: "material", Texts: []string{"ge", "si"}}},
	})
	if err != nil || len(page.Items) != 0 || page.Total != 0 {
		t.Fatalf("material ∩ capacitor: %v total=%d err=%v",
			designations(page), page.Total, err)
	}
}

// suiteSearchValidation — ошибки валидации запроса (D7, неизвестные коды).
func suiteSearchValidation(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	_, err := svc.Search(ctx, SearchQuery{
		Parameters: []ParameterFilter{{Parameter: "nosuch", Min: ptr(1.0)}},
	})
	wantDomainError(t, err, domain.CodeUnknownParameter, "unknown parameter «nosuch»")

	_, err = svc.Search(ctx, SearchQuery{
		Kind:       domain.KindResistor,
		Parameters: []ParameterFilter{{Parameter: "hfe", Min: ptr(1.0)}},
	})
	wantDomainError(t, err, domain.CodeParameterNotApplicable,
		"parameter «hfe» is not applicable to kind resistor")

	_, err = svc.Search(ctx, SearchQuery{
		Attributes: []AttributeFilter{{Attribute: "nosuch", Text: "x"}},
	})
	wantDomainError(t, err, domain.CodeUnknownAttribute, "unknown attribute «nosuch»")

	_, err = svc.Search(ctx, SearchQuery{
		Kind:       domain.KindTransistor,
		Attributes: []AttributeFilter{{Attribute: "polarized", Num: 1, HasNum: true}},
	})
	wantDomainError(t, err, domain.CodeAttributeNotApplicable,
		"attribute «polarized» is not applicable to kind transistor")

	// Логический атрибут в фильтре — ошибка валидации сервисом
	// (num_value у bool всегда NULL — фильтр молча давал бы пустой
	// результат), в любой форме значения.
	_, err = svc.Search(ctx, SearchQuery{
		Attributes: []AttributeFilter{{Attribute: "polarized", Num: 1, HasNum: true}},
	})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"attribute filter «polarized»: boolean attributes are not supported in filters")
	_, err = svc.Search(ctx, SearchQuery{
		Attributes: []AttributeFilter{{Attribute: "esdSensitive", Text: "true"}},
	})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"attribute filter «esdSensitive»: boolean attributes are not supported in filters")

	_, err = svc.Search(ctx, SearchQuery{Kind: domain.Kind("thyristor")})
	wantDomainError(t, err, domain.CodeValidationFailed, "unknown device kind «thyristor»")

	// Набор id: неположительное значение, дубликат и потолок набора.
	_, err = svc.Search(ctx, SearchQuery{IDs: []int64{5, 0}})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"id filter: a positive integer is expected (got 0)")
	_, err = svc.Search(ctx, SearchQuery{IDs: []int64{5, -3}})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"id filter: a positive integer is expected (got -3)")
	_, err = svc.Search(ctx, SearchQuery{IDs: []int64{7, 9, 7}})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"id filter: value 7 is set more than once")
	tooMany := make([]int64, SearchIDsMax+1)
	for i := range tooMany {
		tooMany[i] = int64(i + 1)
	}
	_, err = svc.Search(ctx, SearchQuery{IDs: tooMany})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"id filter: no more than 200 values are allowed")

	// Мультивыбор словарного поля: дубликат значения набора.
	_, err = svc.Search(ctx, SearchQuery{
		Fields: []FieldFilter{{Field: "material", Texts: []string{"si", "ge", "si"}}},
	})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"field filter «material»: value «si» is set more than once")
}

// suiteSearchValues — колонки значений строк поиска: пакетная
// проекция параметров и атрибутов в строки страницы (порядок запроса,
// отсутствующий код — нет элемента), агрегация численных границ по строкам
// записи (тип + исполнения), сохранение формы и условий одиночной строки,
// приоритет текстовых данных типа над исполнениями, атрибуты text/num,
// валидация кодов (известность, применимость к классу, логические
// атрибуты, дубликат, потолок набора).
func suiteSearchValues(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices
	seedTransistors(t, svc)
	mustUpsert(t, svc, DeviceInput{
		Name:       "К50-35",
		Attributes: []catalog.AttributeValue{{Attribute: "polarized", Bool: ptr(true)}},
		Variants: &[]VariantInput{
			{Label: "160 В", Sections: []SectionInput{
				section("parameters", pvExact("Vnom", 160), pvRange("Cnom", 1000000, 10000000)),
			}},
			{Label: "25 В", Sections: []SectionInput{
				section("parameters", pvExact("Vnom", 25), pvRange("Cnom", 47000000, 4700000000)),
			}},
		},
	})
	mustUpsert(t, svc, DeviceInput{
		Name: "К10-17Б",
		Sections: []SectionInput{
			section("parameters", pvText("TCC", "Н30"), pvExact("Vnom", 25)),
		},
		Variants: &[]VariantInput{
			{Label: "25 В", Sections: []SectionInput{
				section("parameters", pvText("TCC", "М75"),
					pvExact("Vnom", 25), pvRange("Cnom", 22, 1000000)),
			}},
		},
	})

	valuesOf := func(page SearchPage, designation string) []SearchValue {
		for _, it := range page.Items {
			if it.Designation == designation {
				return it.Values
			}
		}
		return nil
	}

	// Численные по строкам типа и исполнений — агрегат границ MIN/MAX;
	// текстовый TCC К50-35 отсутствует — элемента нет; порядок — запрос.
	page, err := svc.Search(ctx, SearchQuery{
		Kind:   domain.KindCapacitor,
		Values: []ValueColumn{{Code: "Vnom"}, {Code: "TCC"}},
	})
	if err != nil {
		t.Fatalf("значения: %v", err)
	}
	k50 := valuesOf(page, "К50-35")
	if len(k50) != 1 || k50[0].Column.Code != "Vnom" ||
		k50[0].Value.Min == nil || *k50[0].Value.Min != 25 ||
		k50[0].Value.Max == nil || *k50[0].Value.Max != 160 {
		t.Fatalf("Vnom К50-35 (агрегат исполнений): %+v", k50)
	}
	k10 := valuesOf(page, "К10-17Б")
	if len(k10) != 2 || k10[0].Column.Code != "Vnom" ||
		k10[0].Value.Min == nil || *k10[0].Value.Min != 25 ||
		k10[0].Value.Max == nil || *k10[0].Value.Max != 25 {
		t.Fatalf("Vnom К10-17Б (тип + исполнение — агрегат): %+v", k10)
	}
	if k10[1].Column.Code != "TCC" || k10[1].Value.Text == nil || *k10[1].Value.Text != "Н30" {
		t.Fatalf("TCC К10-17Б (данные типа поверх исполнения): %+v", k10)
	}

	// Одиночная строка сохраняет форму и условия: диапазон hfe,
	// односторонние Icbo (at_most) и fT (at_least, у BC547B) с условиями
	// измерения; одиночное точное — VceoMax.
	page, err = svc.Search(ctx, SearchQuery{
		Kind:   domain.KindTransistor,
		Values: []ValueColumn{{Code: "hfe"}, {Code: "Icbo"}, {Code: "fT"}, {Code: "VceoMax"}},
	})
	if err != nil {
		t.Fatalf("значения транзисторов: %v", err)
	}
	kt := valuesOf(page, "КТ315Б")
	if len(kt) != 3 {
		t.Fatalf("колонки КТ315Б: %+v", kt)
	}
	if kt[0].Value.Min == nil || *kt[0].Value.Min != 50 || kt[0].Value.Max == nil ||
		*kt[0].Value.Max != 350 || len(kt[0].Value.Conditions) != 2 {
		t.Fatalf("hfe КТ315Б (диапазон с условиями): %+v", kt[0].Value)
	}
	if kt[1].Value.Min != nil || kt[1].Value.Max == nil || *kt[1].Value.Max != 0.5 ||
		len(kt[1].Value.Conditions) != 2 {
		t.Fatalf("Icbo КТ315Б (at_most с условиями): %+v", kt[1].Value)
	}
	if kt[2].Value.Exact == nil || *kt[2].Value.Exact != 20 ||
		kt[2].Value.Min != nil || kt[2].Value.Max != nil {
		t.Fatalf("VceoMax КТ315Б (точное значение): %+v", kt[2].Value)
	}
	bc := valuesOf(page, "BC547B")
	if len(bc) != 3 || bc[1].Value.Min == nil || *bc[1].Value.Min != 300000000 ||
		bc[1].Value.Max != nil || len(bc[1].Value.Conditions) != 2 {
		t.Fatalf("fT BC547B (at_least с условиями): %+v", bc)
	}

	// Атрибуты: текст и число, отсутствующий код — нет элемента.
	page, err = svc.Search(ctx, SearchQuery{
		Kind: domain.KindTransistor,
		Values: []ValueColumn{
			{Code: "description", Attr: true}, {Code: "yearFrom", Attr: true},
		},
	})
	if err != nil {
		t.Fatalf("атрибуты: %v", err)
	}
	mp := valuesOf(page, "МП39")
	if len(mp) != 1 || mp[0].Column.Code != "description" ||
		mp[0].Value.Text == nil || *mp[0].Value.Text != "низкочастотный" {
		t.Fatalf("description МП39: %+v", mp)
	}
	if kt := valuesOf(page, "КТ315Б"); len(kt) != 1 || kt[0].Column.Code != "yearFrom" ||
		kt[0].Value.Exact == nil || *kt[0].Value.Exact != 1967 {
		t.Fatalf("yearFrom КТ315Б: %+v", kt)
	}

	// Параметр и атрибут — разные пространства кодов: набор из тех и
	// прочих легален.
	if _, err = svc.Search(ctx, SearchQuery{
		Kind: domain.KindTransistor,
		Values: []ValueColumn{
			{Code: "hfe"}, {Code: "structure", Attr: true}, {Code: "yearFrom", Attr: true},
		},
	}); err != nil {
		t.Fatalf("параметры и атрибуты вместе: %v", err)
	}

	// Валидация: неизвестные коды, применимость к классу, логический
	// атрибут, дубликат и потолок набора.
	_, err = svc.Search(ctx, SearchQuery{Values: []ValueColumn{{Code: "nosuch"}}})
	wantDomainError(t, err, domain.CodeUnknownParameter, "unknown parameter «nosuch»")
	_, err = svc.Search(ctx, SearchQuery{Values: []ValueColumn{{Code: "nosuch", Attr: true}}})
	wantDomainError(t, err, domain.CodeUnknownAttribute, "unknown attribute «nosuch»")
	_, err = svc.Search(ctx, SearchQuery{
		Kind:   domain.KindResistor,
		Values: []ValueColumn{{Code: "hfe"}},
	})
	wantDomainError(t, err, domain.CodeParameterNotApplicable,
		"parameter «hfe» is not applicable to kind resistor")
	_, err = svc.Search(ctx, SearchQuery{
		Kind:   domain.KindTransistor,
		Values: []ValueColumn{{Code: "polarized", Attr: true}},
	})
	wantDomainError(t, err, domain.CodeAttributeNotApplicable,
		"attribute «polarized» is not applicable to kind transistor")
	_, err = svc.Search(ctx, SearchQuery{
		Kind:   domain.KindCapacitor,
		Values: []ValueColumn{{Code: "polarized", Attr: true}},
	})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"value column «attr.polarized»: boolean attributes are not supported in value columns")
	_, err = svc.Search(ctx, SearchQuery{
		Values: []ValueColumn{{Code: "hfe"}, {Code: "hfe"}},
	})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"value column «hfe» is set more than once")
	_, err = svc.Search(ctx, SearchQuery{
		Values: []ValueColumn{
			{Code: "description", Attr: true}, {Code: "description", Attr: true},
		},
	})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"value column «attr.description» is set more than once")
	tooManyCols := make([]ValueColumn, SearchValuesMax+1)
	for i := range tooManyCols {
		tooManyCols[i] = ValueColumn{Code: fmt.Sprintf("c%d", i)}
	}
	_, err = svc.Search(ctx, SearchQuery{Values: tooManyCols})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"value columns: no more than 16 codes are allowed")
}

// suiteDeleteCascade — каскадное удаление записи с данными и ссылками,
// чистка сирот производителей.
func suiteDeleteCascade(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices
	seedTransistors(t, svc)
	mustUpsert(t, svc, DeviceInput{
		Name:    "КТ315Б",
		Analogs: &[]AnalogInput{{Designation: "BC547B"}},
	})

	card, _, _ := svc.Get(ctx, "transistor", "КТ315Б")
	id := card.ID

	if _, dataBefore, _ := app.Revisions(ctx); true {
		deleted, err := svc.Delete(ctx, "transistor", "кт315б")
		if err != nil || !deleted {
			t.Fatalf("delete: %v %v", deleted, err)
		}
		if _, dataAfter, _ := app.Revisions(ctx); dataAfter != dataBefore+1 {
			t.Fatalf("data_revision после удаления: %d → %d", dataBefore, dataAfter)
		}
	}
	if _, ok, _ := svc.Get(ctx, "transistor", "КТ315Б"); ok {
		t.Fatal("запись не удалена")
	}
	if _, ok, _ := svc.GetByID(ctx, id); ok {
		t.Fatal("запись не удалена по id")
	}
	// Ссылка-аналог удалена с обеих сторон.
	b, _, _ := svc.Get(ctx, "transistor", "BC547B")
	if len(b.Backlinks) != 0 || len(b.Analogs) != 0 {
		t.Fatalf("ссылки после удаления: %+v %+v", b.Backlinks, b.Analogs)
	}
	// Сироты производителей вычищены.
	if n, err := app.db.CountManufacturers(ctx); err != nil || n != 0 {
		t.Fatalf("производители-сироты: %d (err %v)", n, err)
	}
	// Повторное удаление — false без инкремента ревизии
	// (атомарное удаление по ключу: пустого успеха не бывает).
	_, dataAfter, _ := app.Revisions(ctx)
	if deleted, _ := svc.Delete(ctx, "transistor", "КТ315Б"); deleted {
		t.Fatal("повторное удаление вернуло true")
	}
	if _, dataNext, _ := app.Revisions(ctx); dataNext != dataAfter {
		t.Fatalf("data_revision при удалении отсутствующей: %d → %d", dataAfter, dataNext)
	}
	// Удаление без класса — детерминированно первая запись по kind_code.
	if deleted, _ := svc.Delete(ctx, "", "МП39"); !deleted {
		t.Fatal("удаление без класса не нашло запись")
	}
	if _, ok, _ := svc.Get(ctx, "transistor", "МП39"); ok {
		t.Fatal("запись не удалена без класса")
	}
}

// suiteCreate — режим «только создание» (POST REST): существующая запись —
// отказ already_exists без применения секций и без инкремента ревизии;
// новая запись создаётся (Added), повтор — уже конфликт.
func suiteCreate(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices
	seedTransistors(t, svc)

	_, dataBefore, _ := app.Revisions(ctx)
	_, err := svc.Create(ctx, DeviceInput{
		Name:          "КТ315Б",
		Attributes:    []catalog.AttributeValue{attrText("package", "КТ-13")},
		Manufacturers: &[]string{"Захват"},
	})
	wantDomainError(t, err, domain.CodeAlreadyExists, "record «КТ315Б» already exists")

	// Секции проигравшего не применены, ревизия не двигалась.
	card, ok, err := svc.Get(ctx, "transistor", "КТ315Б")
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if len(card.Attributes) != 3 || card.Attributes[0].Code != "structure" {
		t.Fatalf("атрибуты изменены конфликтом Create: %+v", card.Attributes)
	}
	if !slices.Equal(card.Manufacturers, []string{"Восход", "Терма"}) {
		t.Fatalf("производители изменены конфликтом Create: %v", card.Manufacturers)
	}
	if _, dataAfter, _ := app.Revisions(ctx); dataAfter != dataBefore {
		t.Fatalf("data_revision при конфликте Create: %d → %d", dataBefore, dataAfter)
	}

	// Новая запись — Added; повтор — конфликт.
	in := DeviceInput{
		Name:       "ГТ109Г",
		Attributes: []catalog.AttributeValue{attrText("structure", "pnp")},
	}
	if out, err := svc.Create(ctx, in); err != nil || out != OutcomeAdded {
		t.Fatalf("create: %v %v", out, err)
	}
	_, err = svc.Create(ctx, in)
	wantDomainError(t, err, domain.CodeAlreadyExists, "record «ГТ109Г» already exists")
}

// suiteFieldsRewriteOnUpdate — обновление перезаписывает и продукты
// разбора обозначения: после прямого изменения designation_fields в БД
// (имитация дрейфа грамматики) Upsert восстановления восстанавливает
// инвариант «хранимые поля = продукты разбора ∪ explicit».
func suiteFieldsRewriteOnUpdate(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices
	seedTransistors(t, svc)

	// Дрейф: продукт разбора потерян, добавлено устаревшее поле.
	card, _, _ := svc.Get(ctx, "transistor", "КТ315Б")
	tx, err := app.db.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := tx.DeleteDesignationFields(ctx, card.ID, []string{"dev_number"}); err != nil {
		t.Fatalf("удаление полей: %v", err)
	}
	if err := tx.InsertDesignationFields(ctx, card.ID, []domain.Field{
		domain.TextField("stale", "x"),
	}); err != nil {
		t.Fatalf("вставка полей: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	// Обновление с секцией fields: хранимые поля = продукты разбора ∪
	// explicit — продукт восстановлен, устаревшее поле удалено.
	fields := []domain.Field{domain.TextField("category", "switching")}
	if out := mustUpsert(t, svc, DeviceInput{
		Name:   "КТ315Б",
		Fields: &fields,
	}); out != OutcomeUpdatedExisting {
		t.Fatalf("обновление: %s", out)
	}
	card, _, _ = svc.Get(ctx, "transistor", "КТ315Б")
	if _, ok := card.FieldByName("dev_number"); !ok {
		t.Fatalf("продукт разбора не восстановлен: %+v", card.Fields)
	}
	if f, ok := card.FieldByName("material"); !ok || f.String() != "si" {
		t.Fatalf("продукт material: %+v", f)
	}
	if f, ok := card.FieldByName("category"); !ok || f.String() != "switching" {
		t.Fatalf("явное поле category: %+v", f)
	}
	if _, ok := card.FieldByName("stale"); ok {
		t.Fatalf("устаревшее поле пережило обновление: %+v", card.Fields)
	}

	// Обновление без секции fields: явные поля сохраняются, продукты
	// перезаписываются (drift-поля классифицируются как явные).
	tx, err = app.db.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := tx.DeleteDesignationFields(ctx, card.ID, []string{"dev_number"}); err != nil {
		t.Fatalf("удаление полей: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if out := mustUpsert(t, svc, DeviceInput{
		Name:       "КТ315Б",
		Attributes: []catalog.AttributeValue{attrText("package", "КТ-13")},
	}); out != OutcomeUpdatedExisting {
		t.Fatalf("обновление без секции: %s", out)
	}
	card, _, _ = svc.Get(ctx, "transistor", "КТ315Б")
	if _, ok := card.FieldByName("dev_number"); !ok {
		t.Fatalf("продукт не восстановлен без секции fields: %+v", card.Fields)
	}
	if f, ok := card.FieldByName("category"); !ok || f.String() != "switching" {
		t.Fatalf("явное поле category изменено: %+v", f)
	}
}

// suiteRevisions — счётчики ревизий: инкремент только при фактическом
// изменении (Skipped не меняет).
func suiteRevisions(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	catBefore, dataBefore, _ := app.Revisions(ctx)
	mustUpsert(t, svc, DeviceInput{
		Name:       "КТ315Б",
		Attributes: []catalog.AttributeValue{attrText("structure", "npn")},
	})
	catAfter, dataAfter, _ := app.Revisions(ctx)
	if catAfter != catBefore || dataAfter != dataBefore+1 {
		t.Fatalf("ревизии после добавления: catalog %d→%d data %d→%d",
			catBefore, catAfter, dataBefore, dataAfter)
	}

	// Идемпотентный повтор — Skipped, ревизии на месте.
	mustUpsert(t, svc, DeviceInput{
		Name:       "КТ315Б",
		Attributes: []catalog.AttributeValue{attrText("structure", "npn")},
	})
	_, dataAgain, _ := app.Revisions(ctx)
	if dataAgain != dataAfter {
		t.Fatalf("data_revision при Skipped: %d → %d", dataAfter, dataAgain)
	}

	// Импорт каталога меняет только catalog_revision (новый код несёт
	// название на en — правило импорта, D14).
	changed, err := app.Services().Catalog.Import(ctx, catalog.Input{
		Units: []catalog.UnitDef{{Code: "test_unit"}},
		Names: map[catalog.NameKey]catalog.Localized{
			{Entity: catalog.NameUnits, Code: "test_unit", Field: catalog.NameField}: {"en": "test unit"},
		},
	})
	if err != nil {
		t.Fatalf("импорт каталога: %v", err)
	}
	if !changed {
		t.Fatal("импорт новой единицы: ожидалось изменение каталога")
	}
	catNext, dataNext, _ := app.Revisions(ctx)
	if catNext != catAfter+1 || dataNext != dataAgain {
		t.Fatalf("ревизии после каталога: catalog %d→%d data %d→%d",
			catAfter, catNext, dataAgain, dataNext)
	}

	// Повторный импорт идентичного каталога — без изменений: признак
	// false, запись и инкремент catalog_revision не выполняются.
	changed, err = app.Services().Catalog.Import(ctx, catalog.Input{
		Units: []catalog.UnitDef{{Code: "test_unit"}},
	})
	if err != nil {
		t.Fatalf("повторный импорт каталога: %v", err)
	}
	if changed {
		t.Fatal("повторный импорт идентичного каталога отмечен изменением")
	}
	catAgain, _, _ := app.Revisions(ctx)
	if catAgain != catNext {
		t.Fatalf("повторный импорт двинул catalog_revision: %d → %d", catNext, catAgain)
	}
}

// suiteChangeFeed — поток событий изменений (change feed):
// событие и изменение данных — одна транзакция. Create/Upsert — created/
// updated с ревизией == data_revision; Skipped событий не оставляет
// и ревизию не двигает; Delete — deleted с device_id; курсор — id события.
func suiteChangeFeed(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	// Создание: событие created, ревизия события == data_revision /stats.
	st, err := app.Stats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if out := mustUpsert(t, svc, DeviceInput{
		Name:       "КТ315Б",
		Attributes: []catalog.AttributeValue{attrText("structure", "npn")},
	}); out != OutcomeAdded {
		t.Fatalf("исход: %s", out)
	}
	page, err := svc.Changes(ctx, 0, ChangesLimitMax)
	if err != nil {
		t.Fatalf("changes: %v", err)
	}
	if len(page.Events) != 1 {
		t.Fatalf("событий после создания: %d: %+v", len(page.Events), page.Events)
	}
	created := page.Events[0]
	if created.Op != ChangeOpCreated || created.Designation != "КТ315Б" ||
		created.Kind != domain.KindTransistor || created.DeviceID == 0 {
		t.Fatalf("событие created: %+v", created)
	}
	st, err = app.Stats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if created.Revision != st.DataRevision {
		t.Fatalf("ревизия события %d != data_revision %d", created.Revision, st.DataRevision)
	}
	if page.DataRevision != st.DataRevision {
		t.Fatalf("data_revision страницы %d != %d", page.DataRevision, st.DataRevision)
	}

	// Обновление: событие updated с device_id существующей записи.
	card, found, err := svc.Get(ctx, domain.KindTransistor, "КТ315Б")
	if err != nil || !found {
		t.Fatalf("карточка: %v %v", found, err)
	}
	if out := mustUpsert(t, svc, DeviceInput{
		Name:       "КТ315Б",
		Attributes: []catalog.AttributeValue{attrText("structure", "npn"), attrText("package", "КТ-13")},
	}); out != OutcomeUpdatedExisting {
		t.Fatalf("исход обновления: %s", out)
	}
	page, err = svc.Changes(ctx, created.ID, ChangesLimitMax)
	if err != nil {
		t.Fatalf("changes: %v", err)
	}
	if len(page.Events) != 1 || page.Events[0].Op != ChangeOpUpdated ||
		page.Events[0].Designation != "КТ315Б" || page.Events[0].DeviceID != card.ID {
		t.Fatalf("событие updated: %+v", page.Events)
	}
	updated := page.Events[0]

	// Skipped: событий нет и ревизия не выросла (каноническое сравнение
	// до записи в БД).
	_, dataBefore, _ := app.Revisions(ctx)
	if out := mustUpsert(t, svc, DeviceInput{
		Name:       "КТ315Б",
		Attributes: []catalog.AttributeValue{attrText("structure", "npn"), attrText("package", "КТ-13")},
	}); out != OutcomeSkipped {
		t.Fatalf("исход повтора: %s", out)
	}
	if page, err = svc.Changes(ctx, updated.ID, ChangesLimitMax); err != nil || len(page.Events) != 0 {
		t.Fatalf("события при Skipped: %+v err=%v", page.Events, err)
	}
	if _, dataAfter, _ := app.Revisions(ctx); dataAfter != dataBefore {
		t.Fatalf("data_revision при Skipped: %d → %d", dataBefore, dataAfter)
	}

	// Удаление: событие deleted с device_id удалённой записи.
	if deleted, _ := svc.Delete(ctx, domain.KindTransistor, "кт315б"); !deleted {
		t.Fatal("удаление не выполнено")
	}
	page, err = svc.Changes(ctx, updated.ID, ChangesLimitMax)
	if err != nil {
		t.Fatalf("changes: %v", err)
	}
	if len(page.Events) != 1 || page.Events[0].Op != ChangeOpDeleted ||
		page.Events[0].DeviceID != card.ID || page.Events[0].Designation != "КТ315Б" {
		t.Fatalf("событие deleted: %+v", page.Events)
	}

	// Курсор за концом — пустая страница (не nil) с текущей ревизией.
	if page, err = svc.Changes(ctx, page.Events[0].ID, 10); err != nil ||
		len(page.Events) != 0 || page.DataRevision == 0 {
		t.Fatalf("за концом фида: %+v err=%v", page, err)
	}

	// Валидация: after < 0 и limit вне диапазона — domain-ошибки
	// (тот же контракт, что у REST).
	_, err = svc.Changes(ctx, -1, ChangesDefaultLimit)
	wantDomainError(t, err, domain.CodeValidationFailed,
		"parameter after: a non-negative integer is expected")
	for _, limit := range []int{0, ChangesLimitMax + 1} {
		_, err = svc.Changes(ctx, 0, limit)
		wantDomainError(t, err, domain.CodeValidationFailed,
			"parameter limit: an integer from 1 to 1000 is expected")
	}
}

// suiteParameterStats — фасетные агрегаты класса: границы
// численных параметров по смешанным формам значений (range/exact/
// at_least/at_most — семантика фильтров поиска), частоты enum-значений
// по записям, валидация класса; порядок параметров — алфавит кодов.
func suiteParameterStats(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	seedTransistors(t, svc)
	st, err := svc.ParameterStats(ctx, domain.KindTransistor)
	if err != nil {
		t.Fatalf("parameter stats: %v", err)
	}
	if st.Kind != domain.KindTransistor || st.DataRevision == 0 {
		t.Fatalf("класс/ревизия: %+v", st)
	}
	byCode := make(map[string]ParameterStat, len(st.Parameters))
	var order []string
	for _, p := range st.Parameters {
		byCode[p.Parameter] = p
		order = append(order, p.Parameter)
	}
	if !slices.IsSorted(order) {
		t.Fatalf("порядок параметров не алфавитный: %v", order)
	}
	bound := func(code string) (float64, float64, bool, bool) {
		t.Helper()
		p, ok := byCode[code]
		if !ok {
			t.Fatalf("параметр %s отсутствует: %v", code, order)
		}
		var min, max float64
		if p.Min != nil {
			min = *p.Min
		}
		if p.Max != nil {
			max = *p.Max
		}
		return min, max, p.Min != nil, p.Max != nil
	}
	// hfe: range 50–350 / 200–450 / 20–50 → 20..450; VceoMax: 20/45/15 →
	// 15..45 (точные значения участвуют в обеих границах).
	if min, max, _, _ := bound("hfe"); min != 20 || max != 450 {
		t.Fatalf("hfe: %v..%v, ожидалось 20..450", min, max)
	}
	if min, max, _, _ := bound("VceoMax"); min != 15 || max != 45 {
		t.Fatalf("VceoMax: %v..%v, ожидалось 15..45", min, max)
	}
	// at_least (fT ≥ 300 МГц) — только нижняя граница; at_most (Icbo ≤ 0.5) —
	// только верхняя; слайдер по ним не отсекает записи фильтра.
	if min, _, hasMin, hasMax := bound("fT"); !hasMin || min != 300000000 || hasMax {
		t.Fatalf("fT: min=%v (%v), hasMax=%v", min, hasMin, hasMax)
	}
	if _, max, hasMin, hasMax := bound("Icbo"); !hasMax || max != 0.5 || hasMin {
		t.Fatalf("Icbo: max=%v, hasMin=%v (%v)", max, hasMin, hasMax)
	}
	if p := byCode["IcMax"]; p.Min == nil || p.Max == nil || *p.Min != 100 || *p.Max != 100 {
		t.Fatalf("IcMax: %+v", p)
	}
	if p := byCode["Temp"]; p.Min == nil || *p.Min != -60 || p.Max == nil || *p.Max != 100 {
		t.Fatalf("Temp (отрицательные): %+v", p)
	}

	// Enum-частоты: значение у двух записей — счётчик 2 (записи, не строки);
	// численный параметр резисторов — односторонней записью (верхняя граница).
	mlt := func(name string, tolerance float64) DeviceInput {
		return DeviceInput{
			Name:   name,
			System: domain.SystemOther,
			Kind:   domain.KindResistor,
			Fields: &[]domain.Field{
				domain.TextField("adjustment", "fixed"),
				domain.TextField("series", "МЛТ"),
			},
			Sections: []SectionInput{
				section("parameters",
					pvText("nominalRow", "E24"),
					pvAtMost("Tolerance", tolerance)),
			},
		}
	}
	mustUpsert(t, svc, mlt("МЛТ-0.5", 5))
	mustUpsert(t, svc, mlt("МЛТ-1", 10))
	st, err = svc.ParameterStats(ctx, domain.KindResistor)
	if err != nil {
		t.Fatalf("parameter stats резисторов: %v", err)
	}
	var rows []ParameterValueFreq
	var tolerance ParameterStat
	for _, p := range st.Parameters {
		if p.Parameter == "nominalRow" {
			rows = p.Values
		}
		if p.Parameter == "Tolerance" {
			tolerance = p
		}
	}
	if len(rows) != 1 || rows[0].Text != "E24" || rows[0].Count != 2 {
		t.Fatalf("nominalRow: %+v", rows)
	}
	if tolerance.Min != nil || tolerance.Max == nil || *tolerance.Max != 10 {
		t.Fatalf("Tolerance: %+v", tolerance)
	}

	// Класс без данных — пустой список параметров (не nil-ошибка).
	st, err = svc.ParameterStats(ctx, domain.KindRelay)
	if err != nil || len(st.Parameters) != 0 {
		t.Fatalf("класс без данных: %+v err=%v", st, err)
	}

	// Новая версия отвергает сужение применимости fT. Для прежних баз,
	// где такие значения уже есть, статистика всё ещё должна их скрывать.
	change := catalog.Input{Parameters: []catalog.ParameterDef{{
		Code: "fT", Group: "electrical", Unit: "Hz",
		ValueType: catalog.ValueAtLeast, SortOrder: 30, Active: true,
		Kinds: []domain.Kind{domain.KindDiode},
	}}}
	changed, err := app.Services().Catalog.Import(ctx, change)
	if de, ok := domain.AsError(err); changed || !ok || de.MsgID != domain.MsgMetaStoredConflict {
		t.Fatalf("несовместимое изменение fT: %v, %v", changed, err)
	}
	view, err := app.ReadView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	legacy, problems := catalog.ApplyCatalog(view.Snapshot, change)
	view.Snapshot = legacy
	st, err = view.ParameterStats(ctx, domain.KindTransistor)
	view.Close()
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	if err != nil {
		t.Fatalf("parameter stats после каталога: %v", err)
	}
	for _, p := range st.Parameters {
		if p.Parameter == "fT" {
			t.Fatalf("неприменимый fT входит в агрегаты транзисторов: %+v", p)
		}
	}

	// Неизвестный класс — ошибка валидации.
	_, err = svc.ParameterStats(ctx, domain.Kind("bogus"))
	wantDomainError(t, err, domain.CodeValidationFailed,
		"unknown device kind «bogus»")
}

// suiteCatalogImport — расширение каталога данными: новая категория
// работает end-to-end без правки кода; неверный каталог отвергается целиком.
func suiteCatalogImport(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices
	cat := app.Services().Catalog

	// Новый код словаря — данными каталога; без названия на en новый код
	// отвергается (правило импорта, D14), с названием — применяется и
	// читается обратно из хранилища.
	_, err := cat.Import(ctx, catalog.Input{
		Categories: []catalog.CategoryDef{{Code: "choke"}},
	})
	if de, ok := domain.AsError(err); !ok || de.MsgID != domain.MsgMetaNameEnRequired {
		t.Fatalf("новый код без name.en: ожидалась meta_name_en_required, получено %v", err)
	}
	if _, err := cat.Import(ctx, catalog.Input{
		Categories: []catalog.CategoryDef{
			{Code: "choke"},
		},
		Names: map[catalog.NameKey]catalog.Localized{
			{Entity: catalog.NameCategories, Code: "choke", Field: catalog.NameField}: {"en": "choke", "ru": "дроссель"},
		},
	}); err != nil {
		t.Fatalf("импорт категории: %v", err)
	}
	snap, err := cat.Snapshot(ctx)
	if err != nil {
		t.Fatalf("снимок: %v", err)
	}
	if names := snap.NamesOf(catalog.DefinitionName(catalog.NameCategories, "choke", catalog.NameField)); names["ru"] != "дроссель" {
		t.Fatalf("хранимые названия категории: %v", names)
	}
	if _, ok := snap.Category("choke"); !ok {
		t.Fatal("категория не появилась в снимке")
	}

	// Новая категория доступна записи — end-to-end.
	drFields := []domain.Field{domain.TextField("category", "choke")}
	if out := mustUpsert(t, svc, DeviceInput{
		Name:   "ДР1",
		System: domain.SystemOther,
		Kind:   domain.KindDiode,
		Fields: &drFields,
	}); out != OutcomeAdded {
		t.Fatalf("исход: %s", out)
	}
	card, ok, err := svc.Get(ctx, "diode", "ДР1")
	if err != nil || !ok {
		t.Fatalf("карточка ДР1: ok=%v err=%v", ok, err)
	}
	if f, ok := card.FieldByName("category"); !ok || f.String() != "choke" {
		t.Fatalf("поле category: %+v", f)
	}

	// Краткая строка расширения без sort_order и priority: порядок и
	// градация действующей строки сохраняются и в БД — запись получает
	// доопределённый вход (FillDefaults). Ненулевой сид-порядок и явная
	// градация — пред-постулаты: при нуле/пустоте проверка вакантна.
	hfeSeed, ok := snap.Parameter("hfe")
	if !ok || hfeSeed.SortOrder == 0 || hfeSeed.Priority == "" {
		t.Fatal("сид hfe без sort_order/priority — проверка сохранения стала бы вакантной")
	}
	wantOrder := hfeSeed.SortOrder
	wantPriority := hfeSeed.Priority
	_, err = cat.Import(ctx, catalog.Input{
		Parameters: []catalog.ParameterDef{{
			Code: "hfe", Group: "electrical", ValueType: catalog.ValueLimits,
			Active: true, Kinds: []domain.Kind{domain.KindTransistor},
		}},
	})
	if err != nil {
		t.Fatalf("импорт каталога: %v", err)
	}
	snap, err = cat.Snapshot(ctx)
	if err != nil {
		t.Fatalf("снимок: %v", err)
	}
	if p, ok := snap.Parameter("hfe"); !ok || p.SortOrder != wantOrder || p.Priority != wantPriority {
		t.Fatalf("hfe после краткого расширения: sort_order=%d priority=%q, ожидались %d/%q",
			p.SortOrder, string(p.Priority), wantOrder, string(wantPriority))
	}

	// Изменение одной только градации у существующего кода — значимое
	// изменение каталога (путь курирования баз после миграции v16):
	// RowsEqual обязан видеть разницу, запись и catalog_revision
	// выполняются, «без изменений» не сообщается.
	hfeCur, ok := snap.Parameter("hfe")
	if !ok {
		t.Fatal("hfe отсутствует")
	}
	row := *hfeCur
	row.Priority = catalog.PriorityTertiary
	changed, err := cat.Import(ctx, catalog.Input{Parameters: []catalog.ParameterDef{row}})
	if err != nil {
		t.Fatalf("импорт градации: %v", err)
	}
	if !changed {
		t.Fatal("priority-only изменение отброшено как «без изменений» — RowsEqual не видит градацию")
	}
	snap, err = cat.Snapshot(ctx)
	if err != nil {
		t.Fatalf("снимок: %v", err)
	}
	if p, ok := snap.Parameter("hfe"); !ok || p.Priority != catalog.PriorityTertiary {
		t.Fatalf("градация hfe после импорта: %q, ожидалась tertiary", string(p.Priority))
	}

	// Неверный каталог — проблемы метасхемы, применение целиком отменено.
	_, err = cat.Import(ctx, catalog.Input{
		Rules: []catalog.RuleDef{{Code: "nosuch_rule"}},
	})
	wantDomainError(t, err, domain.CodeInvalidImportFile,
		"catalog: section validation_rules: unknown rule «nosuch_rule»")

	snap, _ = cat.Snapshot(ctx)
	if _, ok := snap.Category("choke"); !ok {
		t.Fatal("категория потеряна при отвергнутом импорте")
	}
}

// suiteParseSuggest — разбор обозначений и автодополнение.
func suiteParseSuggest(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices
	ds := app.Services().Designations
	seedTransistors(t, svc)

	// Автодетект строгой грамматики.
	p, err := ds.Parse(ctx, "кт315б")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if p.Kind != domain.KindTransistor || p.System != domain.SystemGost || p.Designation != "КТ315Б" {
		t.Fatalf("parse КТ315Б: %+v", p)
	}

	// Бывшие серийные обозначения автодектом не опознаются — только
	// явная система other (разбора нет, канонизация сохраняется).
	p, err = ds.ParseForSystem(ctx, "млт-0.5", domain.SystemOther, domain.KindResistor)
	if err != nil {
		t.Fatalf("parse МЛТ-0.5/other: %v", err)
	}
	if p.Kind != domain.KindResistor || p.System != domain.SystemOther || p.Designation != "МЛТ-0.5" {
		t.Fatalf("parse МЛТ-0.5/other: %+v", p)
	}
	if len(p.Fields) != 0 {
		t.Fatalf("other без полей разбора: %+v", p.Fields)
	}

	if _, err := ds.Parse(ctx, "QXZ-1"); err == nil {
		t.Fatal("бессистемное обозначение должно давать отказ автодетекта")
	}

	sugg, err := ds.Suggest(ctx, "КТ3", "", 10)
	if err != nil {
		t.Fatalf("suggest: %v", err)
	}
	if len(sugg) != 1 || sugg[0].Designation != "КТ315Б" || sugg[0].System != domain.SystemGost {
		t.Fatalf("suggest: %+v", sugg)
	}
	sugg, err = ds.Suggest(ctx, "КТ3", domain.KindResistor, 10)
	if err != nil || len(sugg) != 0 {
		t.Fatalf("suggest по классу: %+v err=%v", sugg, err)
	}
}

// suiteClassificationFields — явные классификационные поля (секция fields):
// пер-полое правило (парсер системы сам не устанавливает поле),
// применимость к классу, коды словарей, семантика секции (nil — не менять,
// задано — заменить целиком) и Skipped по каноническому сравнению.
func suiteClassificationFields(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	// Создание с полями; повторное применение того же входа — Skipped.
	fields := []domain.Field{
		domain.TextField("material", "si"),
		domain.TextField("subclass", "bjt"),
		domain.TextField("category", "general_purpose"),
	}
	in := DeviceInput{Name: "MJE340", System: domain.SystemOther, Kind: domain.KindTransistor, Fields: &fields}
	if out := mustUpsert(t, svc, in); out != OutcomeAdded {
		t.Fatalf("исход: %v", out)
	}
	if out := mustUpsert(t, svc, in); out != OutcomeSkipped {
		t.Fatalf("повтор: %v", out)
	}
	card, found, err := svc.Get(ctx, domain.KindTransistor, "MJE340")
	if err != nil || !found {
		t.Fatalf("карточка: %v %v", err, found)
	}
	if f, ok := card.FieldByName("category"); !ok || f.Text != "general_purpose" {
		t.Fatalf("category: %v", f)
	}

	// Замена набора целиком: category исчезает, material меняется.
	fields2 := []domain.Field{domain.TextField("material", "ge")}
	in.Fields = &fields2
	if out := mustUpsert(t, svc, in); out != OutcomeUpdatedExisting {
		t.Fatalf("замена: %v", out)
	}
	card, _, _ = svc.Get(ctx, domain.KindTransistor, "MJE340")
	if f, ok := card.FieldByName("material"); !ok || f.Text != "ge" {
		t.Fatalf("material после замены: %v", f)
	}
	if _, ok := card.FieldByName("category"); ok {
		t.Fatal("category не удалён заменой набора")
	}

	// nil — не менять: поля сохраняются.
	in.Fields = nil
	if out := mustUpsert(t, svc, in); out != OutcomeSkipped {
		t.Fatalf("nil-секция: %v", out)
	}

	// Пер-полое правило: поле парсера системы явно не задаётся.
	bad := []domain.Field{domain.TextField("material", "si")}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "КТ315Б", Fields: &bad})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"field «material» is derived from the designation by the gost parser and cannot be set explicitly")
	// Грамматические поля — только записям other; для строгой системы
	// они недопустимы (устанавливает парсер либо не задаются вовсе).
	bad = []domain.Field{domain.NumField("dev_number", 315)}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "КТ315Б", Fields: &bad})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"field «dev_number» is derived from the designation by the gost parser and cannot be set explicitly")
	// Посторонний код поля отвергается и для other.
	bad = []domain.Field{domain.TextField("bogus", "x")}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "MJE340", System: domain.SystemOther, Kind: domain.KindTransistor, Fields: &bad})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"unknown classification field «bogus» (allowed: material, subclass, adjustment, category, assembly)")
	// Применимость к классу: adjustment — только резисторы/конденсаторы.
	bad = []domain.Field{domain.TextField("adjustment", "variable")}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "MJE340", System: domain.SystemOther, Kind: domain.KindTransistor, Fields: &bad})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"field «adjustment» is not applicable to kind transistor")
	// Коды словарей и диапазон assembly.
	bad = []domain.Field{domain.TextField("subclass", "thyristor2")}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "MJE340", System: domain.SystemOther, Kind: domain.KindTransistor, Fields: &bad})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"unknown subclass «thyristor2» (allowed: bjt, fet, ujt, avalanche, thyristor, triac, rectifier, zener, varicap, tunnel, gunn, generator, led, detector, signal, multiplier, magnetic, photo or a localized display name)")
	bad = []domain.Field{domain.TextField("category", "bogus")}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "MJE340", System: domain.SystemOther, Kind: domain.KindTransistor, Fields: &bad})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"unknown category «bogus» (allowed: audio, composite, emi_suppression, fast, general_purpose, high_voltage, lownoise, power, precision, pulse, rf, switching)")
	bad = []domain.Field{domain.NumField("assembly", 2)}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "MJE340", System: domain.SystemOther, Kind: domain.KindTransistor, Fields: &bad})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"value of field assembly must be 0 or 1")
	// Дубликат поля.
	bad = []domain.Field{domain.TextField("material", "si"), domain.TextField("material", "ge")}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "MJE340", System: domain.SystemOther, Kind: domain.KindTransistor, Fields: &bad})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"classification field «material» is set more than once")

	// Грамматические поля other: типы значений и канонизация.
	bad = []domain.Field{domain.NumField("dev_number", 1.5)}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "MJE340", System: domain.SystemOther, Kind: domain.KindTransistor, Fields: &bad})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"value of field dev_number must be a positive integer")
	bad = []domain.Field{domain.TextField("series", "  ")}
	_, err = svc.Upsert(ctx, DeviceInput{Name: "MJE340", System: domain.SystemOther, Kind: domain.KindTransistor, Fields: &bad})
	wantDomainError(t, err, domain.CodeValidationFailed,
		"value of field series must be a non-empty string")
	other := []domain.Field{
		domain.TextField("series", "мje"),
		domain.NumField("dev_number", 340),
		domain.TextField("letters", "A"),
	}
	if out := mustUpsert(t, svc, DeviceInput{
		Name: "MJE340X", System: domain.SystemOther, Kind: domain.KindTransistor, Fields: &other,
	}); out != OutcomeAdded {
		t.Fatalf("исход: %v", out)
	}
	card, _, _ = svc.Get(ctx, domain.KindTransistor, "MJE340X")
	if f, ok := card.FieldByName("series"); !ok || f.Text != "МJE" {
		t.Fatalf("series после канонизации: %+v", f)
	}
	if f, ok := card.FieldByName("dev_number"); !ok || !f.IsNum || f.Num != 340 {
		t.Fatalf("dev_number: %+v", f)
	}
	if f, ok := card.FieldByName("letters"); !ok || f.Text != "A" {
		t.Fatalf("letters: %+v", f)
	}

	// Отвергнутый вход не меняет запись (атомарность).
	card, _, _ = svc.Get(ctx, domain.KindTransistor, "MJE340")
	if f, ok := card.FieldByName("material"); !ok || f.Text != "ge" {
		t.Fatalf("material после отказа: %v", f)
	}
}

// Класс удаления проверяется по снимку каталога, а не по стартовому
// реестру domain: класс, добавленный импортом каталога, легитимен
// (единый источник истины — как в Get/Search), неизвестный — ошибка.
func TestDeleteKindBySnapshot(t *testing.T) {
	app := openSuiteApp(t, memoryConfig)
	ctx := context.Background()
	svc := app.Services().Devices

	if _, err := svc.Delete(ctx, "nosuchkind", "X1"); err == nil {
		t.Fatal("неизвестный класс должен отвергаться")
	} else if de, ok := domain.AsError(err); !ok || de.MsgID != domain.MsgKindUnknown {
		t.Fatalf("ожидалась kind_unknown, получено %v", err)
	}

	// Класс, добавленный расширением каталога: валиден для Delete
	// (записи нет — false, но не kind_unknown).
	if _, err := app.Services().Catalog.Import(ctx, catalog.Input{
		Kinds: []catalog.KindDef{{Code: "thyristor"}},
		Names: map[catalog.NameKey]catalog.Localized{
			{Entity: catalog.NameKinds, Code: "thyristor", Field: catalog.NameField}: {"en": "thyristor"},
		},
	}); err != nil {
		t.Fatalf("расширение каталога: %v", err)
	}
	found, err := svc.Delete(ctx, "thyristor", "КУ101")
	if err != nil || found {
		t.Fatalf("удаление по классу из снимка: %v %v", found, err)
	}
}

// TestAttrSearchValueVariantLevels — правило колонки attr.<код> при
// отсутствующем значении записи: численные атрибуты исполнений —
// агрегат границ MIN/MAX, text_list — заметки исполнений одной строкой
// через «; » с дедупликацией; пустой вклад строк — элемента нет.
func TestAttrSearchValueVariantLevels(t *testing.T) {
	app := openSuiteApp(t, memoryConfig)
	snap, err := app.Services().Catalog.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("снимок: %v", err)
	}

	// Численный (int) атрибут исполнений: MIN/MAX по исполнениям.
	col := ValueColumn{Code: "yearFrom", Attr: true}
	v, ok := attrSearchValue(col, snap, nil, []storage.AttrRow{
		{Attribute: "yearFrom", Num: ptr(1967.0)},
		{Attribute: "yearFrom", Num: ptr(1992.0)},
	})
	if !ok || v.Value.Min == nil || *v.Value.Min != 1967 ||
		v.Value.Max == nil || *v.Value.Max != 1992 {
		t.Fatalf("численный агрегат исполнений: %+v", v)
	}
	// Значение записи приоритетнее вариантных.
	_, ok = attrSearchValue(col, snap,
		[]storage.AttrRow{{Attribute: "yearFrom", Num: ptr(1980.0)}},
		[]storage.AttrRow{{Attribute: "yearFrom", Num: ptr(1992.0)}})
	if !ok {
		t.Fatal("значение записи не нашлось")
	}

	// text_list: заметки двух исполнений одной строкой, дедупликация.
	listCol := ValueColumn{Code: "notes", Attr: true}
	v, ok = attrSearchValue(listCol, snap, nil, []storage.AttrRow{
		{Attribute: "notes", Texts: []string{"паспорт 24", "общая"}},
		{Attribute: "notes", Texts: []string{"общая", "паспорт 28"}},
	})
	if !ok || v.Value.Text == nil || *v.Value.Text != "паспорт 24; общая; паспорт 28" {
		t.Fatalf("text_list исполнений: %+v", v)
	}

	// Строки без вклада (ни чисел, ни текстов) — элемента нет.
	if _, ok := attrSearchValue(col, snap, nil,
		[]storage.AttrRow{{Attribute: "yearFrom"}}); ok {
		t.Fatal("пустой вклад численных строк дал элемент")
	}
	if _, ok := attrSearchValue(listCol, snap, nil,
		[]storage.AttrRow{{Attribute: "notes"}}); ok {
		t.Fatal("пустой вклад текстовых строк дал элемент")
	}
}

// suiteLegacyConditionUnit воспроизводит базу, в которой предыдущий
// импорт удалил все наборы условий, оставив в карточке явные ток и напряжение.
func suiteLegacyConditionUnit(t *testing.T, factory configFactory) {
	ctx := t.Context()
	app := openSuiteApp(t, factory)
	mustUpsert(t, app.Services().Devices, DeviceInput{
		Name:     "КТ315А",
		Sections: []SectionInput{section("parameters", pvRange("hfe", 40, 60, cond("Ic", 1), cond("Vce", 10)))},
	})
	cur, err := app.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := cur.Parameter("hfe")
	legacy := *p
	legacy.ConditionSets = nil
	tx, err := app.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() //nolint:errcheck — откат при отказе
	if err := tx.WriteCatalog(ctx, catalog.Input{Parameters: []catalog.ParameterDef{legacy}}); err != nil {
		t.Fatal(err)
	}
	if err := tx.BumpCatalogRevision(ctx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	change := catalog.Input{Conditions: []catalog.ConditionDef{{Code: "Ic", Unit: "A"}}}
	changed, err := app.Services().Catalog.Import(ctx, change)
	if de, ok := domain.AsError(err); changed || !ok || de.Code != domain.CodeUnitChanged {
		t.Fatalf("единица сохранённого условия: %v, %v", changed, err)
	}
}
