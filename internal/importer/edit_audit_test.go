package importer

import (
	"strings"
	"testing"

	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/service"
)

func testAnalogEdits(t *testing.T, factory configFactory) {
	app := openApp(t, factory)
	imp := New(app)
	ctx := t.Context()
	run := func(body string, dry bool) Report {
		t.Helper()
		rep, err := imp.Import(ctx, strings.NewReader(body), "edits.json", dry)
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	seed := `{"sources":[{"code":"solo","title":"Book","type":"book"}]}`
	if rep := run(seed, false); rep.HasIssues() {
		t.Fatal(rep)
	}
	// Отказ в одной из трёх связанных записей не должен оставлять
	// неполную карточку или удалять прежний источник из реестра.
	const invalid = `{"transistors":[
 {"name":"КТ315А","sources_add":["solo"],"analogs_add":["КТ315Б","КТ315В"]},
 {"name":"КТ315Б","analogs_add":["КТ315А"]},
 {"name":"КТ315В","attributes":{"yearFrom":2}}
 ]}`
	for _, dry := range []bool{true, false} {
		if rep := run(invalid, dry); rep.Rejected != 3 || rep.Added != 0 {
			t.Fatalf("отказ dry=%v: %+v", dry, rep)
		}
		if src, err := app.Services().Sources.GetByCode(ctx, "solo"); err != nil || src == nil || src.Title != "Book" {
			t.Fatalf("потерян источник: %+v %v", src, err)
		}
		if page, err := app.Services().Devices.Changes(ctx, 0, 10); err != nil || len(page.Events) != 0 {
			t.Fatalf("события при отказе: %+v %v", page, err)
		}
	}
	const valid = `{"transistors":[
 {"name":"КТ315А","analogs_add":["КТ315Б","КТ315В"],"sources_add":["solo"]},
 {"name":"КТ315А","analogs_remove":["КТ315Б"]},
 {"name":"КТ315Б","analogs_add":["КТ315А"]},
 {"name":"КТ315В","analogs_add":["КТ315А"]}
 ]}`
	for _, dry := range []bool{true, false} {
		if rep := run(valid, dry); rep.HasIssues() || rep.Added != 3 || rep.Updated != 1 {
			t.Fatalf("цикл dry=%v: %+v", dry, rep)
		}
	}
	page, err := app.Services().Devices.Changes(ctx, 0, 10)
	if err != nil || len(page.Events) != 4 {
		t.Fatalf("события: %+v %v", page, err)
	}
	for i, e := range page.Events {
		if i < 3 && e.Op != service.ChangeOpCreated || i == 3 && e.Op != service.ChangeOpUpdated || i > 0 && e.Revision <= page.Events[i-1].Revision {
			t.Fatalf("порядок событий: %+v", page.Events)
		}
	}
	check := func(name string, n int) {
		t.Helper()
		card, found, err := app.Services().Devices.Get(ctx, domain.KindTransistor, name)
		if err != nil || !found || len(card.Analogs) != n || n == 1 && card.Analogs[0].Designation != "КТ315В" {
			t.Fatalf("ссылки %s: %+v %v", name, card, err)
		}
	}
	check("КТ315А", 1)
	const forward = `{"transistors":[
 {"name":"КТ315Г","analogs_add":["КТ315Д"]},
 {"name":"КТ315Г","analogs_remove":["КТ315Д"]},
 "КТ315Д"
 ]}`
	for _, dry := range []bool{true, false} {
		if rep := run(forward, dry); rep.HasIssues() || rep.Added != 2 || rep.Updated != 1 {
			t.Fatalf("прямая ссылка dry=%v: %+v", dry, rep)
		}
	}
	check("КТ315Г", 0)
	if rep := run(forward, false); rep.HasIssues() {
		t.Fatal(rep)
	}
	check("КТ315Г", 0)
}

// Посторонняя запись с ошибкой не должна занимать синонимы группы.
func TestRejectedAnalogDoesNotClaimName(t *testing.T) {
	app := openApp(t, memoryConfig)
	imp := New(app)
	const doc = `{"transistors":[
 {"name":"КТ315А","analogs_add":["КТ315Б"],"synonyms_add":["КТ315В"]},
 {"name":"КТ315Б","analogs_add":["КТ315А"]},
 {"name":"КТ315В","analogs_add":["КТ315А","КТ315Г"]}
 ]}`
	for _, dry := range []bool{true, false} {
		rep, err := imp.Import(t.Context(), strings.NewReader(doc), "cycle.json", dry)
		if err != nil || rep.Added != 2 || rep.Rejected != 1 || len(rep.Issues) != 1 || rep.Issues[0].Record != "КТ315В" {
			t.Fatalf("dry=%v, %+v, %v", dry, rep, err)
		}
	}
}
