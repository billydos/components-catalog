package service

import (
	"context"
	"testing"

	"github.com/billydos/components-catalog/internal/domain"
)

// suiteEmptySectionIdempotent — явно пустая секция ([] — очистить) не
// оставляет в состоянии ключа пустой группы: повторный импорт того же
// файла — Skipped, а не Updated на каждом прогоне (регрессия: файлы
// стороннего агента с «ratings»: [] давали Updated при каждом импорте).
func suiteEmptySectionIdempotent(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	// Запись с предельными данными.
	withRatings := DeviceInput{
		Name:   "МЛТ-1",
		System: domain.SystemOther,
		Kind:   domain.KindResistor,
		Sections: []SectionInput{
			section("parameters", pvRange("Rnom", 1, 100)),
			section("ratings", pvExact("Pnom", 1)),
		},
	}
	if out := mustUpsert(t, svc, withRatings); out != OutcomeAdded {
		t.Fatalf("исход: %s, ожидался Added", out)
	}

	// Тот же файл с «ratings»: [] — секция очищается (Updated)…
	cleared := withRatings
	cleared.Sections = []SectionInput{
		section("parameters", pvRange("Rnom", 1, 100)),
		{Section: "ratings"},
	}
	if out := mustUpsert(t, svc, cleared); out != OutcomeUpdatedExisting {
		t.Fatalf("исход очистки: %s, ожидался UpdatedExisting", out)
	}
	card, ok, err := svc.Get(ctx, "resistor", "МЛТ-1")
	if err != nil || !ok {
		t.Fatalf("get: %v %v", ok, err)
	}
	for _, g := range card.Groups {
		if g.Code == "limiting" {
			t.Fatalf("пустая секция не очистила предельные данные: %+v", g)
		}
	}
	// …и повторный импорт того же файла — Skipped.
	if out := mustUpsert(t, svc, cleared); out != OutcomeSkipped {
		t.Fatalf("исход повтора: %s, ожидался Skipped", out)
	}

	// Запись, созданная файлом с пустой секцией, тоже идемпотентна.
	fresh := DeviceInput{
		Name:   "МЛТ-2",
		System: domain.SystemOther,
		Kind:   domain.KindResistor,
		Sections: []SectionInput{
			section("parameters", pvRange("Rnom", 1, 100)),
			{Section: "ratings"},
		},
	}
	if out := mustUpsert(t, svc, fresh); out != OutcomeAdded {
		t.Fatalf("исход: %s, ожидался Added", out)
	}
	if out := mustUpsert(t, svc, fresh); out != OutcomeSkipped {
		t.Fatalf("исход повтора с пустой секцией: %s, ожидался Skipped", out)
	}
}
