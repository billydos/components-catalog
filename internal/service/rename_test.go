package service

import (
	"context"
	"math"
	"slices"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

func suiteRename(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices
	snap, err := app.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Services().Sources.Apply(ctx, []SourceInput{{Code: "ref", Title: "Справочник", Type: "handbook"}}, snap); err != nil {
		t.Fatal(err)
	}
	const old = "ЭП328А-2"
	const name = "3П328А-2"
	const kind = domain.KindTransistor
	get := func(k domain.Kind, designation string) *Card {
		t.Helper()
		card, ok, err := svc.Get(ctx, k, designation)
		if err != nil || !ok {
			t.Fatalf("карточка %s: %v", designation, err)
		}
		return card
	}
	mustUpsert(t, svc, DeviceInput{Name: "3П328Б"})
	mustUpsert(t, svc, DeviceInput{
		Kind: kind, Name: old, System: domain.SystemOther,
		Fields:        &[]domain.Field{domain.TextField("series", "ЭП"), domain.TextField("material", "si")},
		Sources:       &[]SourceRefInput{{Code: "ref", Note: "стр. 1"}},
		Synonyms:      &[]SynonymInput{{Designation: "ЭП328"}},
		Analogs:       &[]AnalogInput{{Designation: "3П328Б", Note: "туда"}},
		Manufacturers: &[]string{"Завод"},
		Attributes:    []catalog.AttributeValue{attrNum("yearFrom", 1980)},
	})
	before := get(kind, old)
	src := RenameSource{ID: before.ID, Designation: old, Version: before.Version}
	mustUpsert(t, svc, DeviceInput{Name: "КТ315Б", Analogs: &[]AnalogInput{{Designation: old, Note: "обратно"}},
		Synonyms: &[]SynonymInput{{Designation: "КТ315В"}}})
	feed, err := svc.Changes(ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	cursor := feed.Events[len(feed.Events)-1].ID

	for _, tc := range []struct {
		label string
		in    DeviceInput
		code  domain.Code
	}{
		{"число вместо материала", DeviceInput{Name: "2N3904", Fields: &[]domain.Field{{Name: "material", Text: "si", IsNum: true, Num: 1}}}, domain.CodeValidationFailed},
		{"бесконечный номер", DeviceInput{Name: "ЭП329", System: domain.SystemOther, Fields: &[]domain.Field{domain.NumField("dev_number", math.Inf(1))}}, domain.CodeValidationFailed},
		{"занято", DeviceInput{Name: " кт315б "}, domain.CodeAlreadyExists},
		{"чужой синоним", DeviceInput{Name: "КТ315В"}, domain.CodeAlreadyExists},
		{"свой синоним сохранён", DeviceInput{Name: "ЭП328", System: domain.SystemOther}, domain.CodeAlreadyExists},
		{"самоссылка", DeviceInput{Name: name, Analogs: &[]AnalogInput{{Designation: old}}}, domain.CodeUnknownAnalog},
		{"ошибка после смены адреса", DeviceInput{Name: name, Attributes: []catalog.AttributeValue{attrNum("yearFrom", 1000)}}, domain.CodeValidationFailed},
		{"другой класс", DeviceInput{Name: "КД522Б"}, domain.CodeDesignationMismatch},
	} {
		t.Run(tc.label, func(t *testing.T) {
			tc.in.Kind = kind
			_, err := svc.Rename(ctx, src, tc.in)
			if de, ok := domain.AsError(err); !ok || de.Code != tc.code {
				t.Fatalf("ожидался %s, получено %v", tc.code, err)
			}
			if card := get(kind, old); card.ID != before.ID || card.Version != src.Version || card.System != domain.SystemOther {
				t.Fatalf("изменён исходник: %+v", card)
			}
			if page, err := svc.Changes(ctx, cursor, 100); err != nil || len(page.Events) != 0 || page.DataRevision != feed.DataRevision {
				t.Fatalf("поток: %+v, %v", page, err)
			}
		})
	}

	card, err := svc.Rename(ctx, src, DeviceInput{Kind: kind, Name: name, Manufacturers: &[]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if card.ID != src.ID || card.Version != src.Version+1 || card.Designation != name || card.System != domain.SystemGost ||
		len(card.Manufacturers) != 0 || len(card.Attributes) != 1 || len(card.Synonyms) != 1 || card.Synonyms[0].Designation != "ЭП328" ||
		len(card.Sources) != 1 || card.Sources[0].Note != "стр. 1" || len(card.Analogs) != 1 || card.Analogs[0].Note != "туда" ||
		len(card.Backlinks) != 1 || card.Backlinks[0].Note != "обратно" {
		t.Fatalf("карточка после переименования: %+v", card)
	}
	if _, ok := card.FieldByName("series"); ok {
		t.Fatal("осталась старая серия")
	}
	if f, ok := card.FieldByName("material"); !ok || f.Text != "ga" {
		t.Fatalf("материал: %+v", f)
	}
	if card.TypeGroup == nil || card.TypeGroup.Base != "3П328" || len(card.TypeGroup.Siblings) != 1 || card.TypeGroup.Siblings[0].Designation != "3П328Б" {
		t.Fatalf("группа типа: %+v", card.TypeGroup)
	}
	if links := get(kind, "КТ315Б").Analogs; len(links) != 1 || links[0].Designation != name {
		t.Fatalf("входящая ссылка: %+v", links)
	}
	if links := get(kind, "3П328Б").Backlinks; len(links) != 1 || links[0].Designation != name {
		t.Fatalf("исходящая ссылка: %+v", links)
	}
	for _, query := range []string{old, name} {
		page, err := svc.Search(ctx, SearchQuery{Kind: kind, Query: query})
		if err != nil || query == old && page.Total != 0 || query == name && (page.Total != 1 || page.Items[0].ID != card.ID) {
			t.Fatalf("поиск %s: %+v, %v", query, page, err)
		}
	}
	page, err := svc.Changes(ctx, cursor, 100)
	if err != nil || len(page.Events) != 1 || page.DataRevision != feed.DataRevision+1 {
		t.Fatalf("поток: %+v, %v", page, err)
	}
	if ev := page.Events[0]; ev.DeviceID != card.ID || ev.PreviousDesignation != old || ev.Designation != name || ev.Op != ChangeOpUpdated {
		t.Fatalf("событие: %+v", ev)
	}

	t.Run("смена системы и явные поля", func(t *testing.T) {
		const name = "2N3906"
		mustUpsert(t, svc, DeviceInput{Kind: kind, Name: name, System: domain.SystemJedec})
		next, err := svc.Rename(ctx, renameSource(t, svc, name), DeviceInput{
			Kind: kind, Name: "ПРОБА33", System: domain.SystemOther,
			FieldsAdd: []domain.Field{domain.TextField("series", "ПРОБА")},
		})
		if err != nil {
			t.Fatal(err)
		}
		if f, ok := next.FieldByName("series"); !ok || f.Text != "ПРОБА" {
			t.Fatalf("перенос полей: %+v", next.Fields)
		}
		if _, ok := next.FieldByName("dev_number"); ok {
			t.Fatalf("остался номер JEDEC: %+v", next.Fields)
		}
	})
	t.Run("смена системы без изменения адреса", func(t *testing.T) {
		const address = "2N3904"
		mustUpsert(t, svc, DeviceInput{Kind: kind, Name: address, System: domain.SystemOther,
			Fields: &[]domain.Field{domain.TextField("series", "OLD")}})
		initial := get(kind, address)
		for _, system := range []domain.System{domain.SystemJedec, domain.SystemOther, domain.SystemJedec} {
			in := DeviceInput{Kind: kind, Name: address, System: system}
			if outcome, err := svc.Upsert(ctx, in); err != nil || outcome != OutcomeUpdatedExisting {
				t.Fatalf("смена системы на %s: %s, %v", system, outcome, err)
			}
			if outcome, err := svc.Upsert(ctx, in); err != nil || outcome != OutcomeSkipped {
				t.Fatalf("повтор: %s, %v", outcome, err)
			}
			got := get(kind, address)
			if got.System != system || got.Version != initial.Version+1 || got.ID != initial.ID {
				t.Fatalf("система и версия: %+v", got)
			}
			initial = got
		}
		if _, err := svc.Rename(ctx, renameSource(t, svc, address), DeviceInput{Kind: kind, Name: "КТ315А"}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("исполнения", func(t *testing.T) {
		mustUpsert(t, svc, DeviceInput{Name: "СП3-33", Variants: &[]VariantInput{{
			Label: "24", Sections: []SectionInput{section("ratings", pvExact("Pnom", 0.125))},
			Attributes: []catalog.AttributeValue{attrText("package", "DIP")},
		}}})
		initial := get(domain.KindResistor, "СП3-33")
		rec, err := svc.Rename(ctx, RenameSource{ID: initial.ID, Version: initial.Version, Designation: initial.Designation},
			DeviceInput{Kind: initial.Kind, Name: "СП3-34", Synonyms: &[]SynonymInput{{Designation: initial.Designation}}})
		if err != nil || len(rec.Variants) != 1 || rec.Variants[0].Label != "24" || len(rec.Variants[0].Groups) != 1 ||
			len(rec.Variants[0].Attributes) != 1 || len(rec.Synonyms) != 1 || rec.Synonyms[0].Designation != initial.Designation {
			t.Fatalf("исполнения и синонимы: %+v, %v", rec, err)
		}
	})
	t.Run("новый адрес совпадает с заменяемым синонимом", func(t *testing.T) {
		owner := get(kind, "КТ315Б")
		promoted, err := svc.Rename(ctx, RenameSource{ID: owner.ID, Version: owner.Version, Designation: owner.Designation},
			DeviceInput{Kind: kind, Name: "КТ315В", Synonyms: &[]SynonymInput{}})
		if err != nil || promoted.ID != owner.ID || len(promoted.Synonyms) != 0 || promoted.Designation != "КТ315В" {
			t.Fatalf("смена синонима: %+v, %v", promoted, err)
		}
	})
	t.Run("конкурентное переименование", func(t *testing.T) {
		expected := RenameSource{ID: card.ID, Designation: card.Designation, Version: card.Version}
		names := []string{"  Alpha  "}
		renamePair(t, svc, svc, [2]RenameSource{expected, expected}, [2]DeviceInput{
			{Kind: kind, Name: "3П328В", Manufacturers: &names}, {Kind: kind, Name: "3П328Г", Manufacturers: &names},
		}, domain.CodeRecordConflict)
		if names[0] != "  Alpha  " {
			t.Fatalf("изменён входной срез: %q", names)
		}
	})
	t.Run("встречные ссылки", func(t *testing.T) {
		mustUpsert(t, svc, DeviceInput{Name: "2N1111"})
		mustUpsert(t, svc, DeviceInput{Name: "2N1112"})
		renamePair(t, svc, svc, [2]RenameSource{renameSource(t, svc, "2N1111"), renameSource(t, svc, "2N1112")}, [2]DeviceInput{
			{Kind: kind, Name: "2N2222", Analogs: &[]AnalogInput{{Designation: "2n1112"}}},
			{Kind: kind, Name: "2N2223", Analogs: &[]AnalogInput{{Designation: "2n1111"}}},
		}, domain.CodeUnknownAnalog)
	})
}

// Два приложения на общем файле не делят пул записи. Проверку версии
// проигравший должен выполнить по уже зафиксированному состоянию.
func TestRenameAcrossSQLiteApps(t *testing.T) {
	cfg := fileConfig(t)
	factory := func(*testing.T) Config { return cfg }
	left := openSuiteApp(t, factory).Services().Devices
	right := openSuiteApp(t, factory).Services().Devices
	mustUpsert(t, left, DeviceInput{Name: "2N1111"})
	src := renameSource(t, left, "2N1111")
	for range 5 {
		renamePair(t, left, right, [2]RenameSource{src, src}, [2]DeviceInput{
			{Kind: domain.KindTransistor, Name: "2N2222"}, {Kind: domain.KindTransistor, Name: "2N3333"},
		}, domain.CodeRecordConflict)
		card, ok, err := left.GetByID(t.Context(), src.ID)
		if err != nil || !ok || card.Version != src.Version+1 {
			t.Fatalf("результат: %+v, %v", card, err)
		}
		if _, err := left.Rename(t.Context(), RenameSource{ID: card.ID, Designation: card.Designation, Version: card.Version},
			DeviceInput{Kind: domain.KindTransistor, Name: src.Designation}); err != nil {
			t.Fatal(err)
		}
		src.Version += 2
	}
}

func renameSource(t *testing.T, svc *DeviceService, name string) RenameSource {
	t.Helper()
	card, ok, err := svc.Get(t.Context(), domain.KindTransistor, name)
	if err != nil || !ok {
		t.Fatalf("карточка %s: %v", name, err)
	}
	return RenameSource{ID: card.ID, Designation: card.Designation, Version: card.Version}
}

func renamePair(t *testing.T, left, right *DeviceService, src [2]RenameSource, in [2]DeviceInput, want domain.Code) {
	t.Helper()
	start := make(chan struct{})
	results := make(chan error, 2)
	for i, svc := range []*DeviceService{left, right} {
		go func() {
			<-start
			_, err := svc.Rename(t.Context(), src[i], in[i])
			results <- err
		}()
	}
	close(start)
	var codes []domain.Code
	for range 2 {
		if err := <-results; err != nil {
			if de, ok := domain.AsError(err); ok {
				codes = append(codes, de.Code)
			} else {
				t.Errorf("переименование: %v", err)
			}
		}
	}
	if !slices.Equal(codes, []domain.Code{want}) {
		t.Fatalf("ожидался один отказ %s, получены %v", want, codes)
	}
}
