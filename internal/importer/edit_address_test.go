package importer

import (
	"strings"
	"testing"

	"github.com/billydos/components-catalog/internal/domain"
)

func TestEditAddressRequiresExplicitSystem(t *testing.T) {
	app := openApp(t, memoryConfig)
	ctx := t.Context()
	imp := New(app)
	const initial = `{"transistors":[
		{"name":"2N3904","system":"other","fields":{"series":"Test","dev_number":42},"manufacturers":["X"]},
		{"name":"C1815","system":"other","manufacturers":["X"]},
		{"name":"2SC1815","system":"jis","manufacturers":["X"]}
	]}`
	if rep, err := imp.Import(ctx, strings.NewReader(initial), "initial.json", false); err != nil || rep.Added != 3 {
		t.Fatalf("создание %+v, %v", rep, err)
	}

	// У 2N3904 автодетект меняет систему и сбрасывает явные поля.
	// Для C1815 он дописывает 2S и выбирает соседнюю запись.
	for _, name := range []string{"2N3904", "C1815"} {
		for _, edit := range []string{
			`"manufacturers_remove":["X"]`, `"manufacturers_remove":[]`,
			`"manufacturers_remove":null`, `"attributes_add":null`, `"variants_update":null`,
		} {
			body := `{"transistors":[{"name":"` + name + `",` + edit + `}]}`
			for _, dry := range []bool{true, false} {
				rep, err := imp.Import(ctx, strings.NewReader(body), "edit.json", dry)
				if err != nil || rep.Rejected != 1 || len(rep.Issues) != 1 ||
					rep.Issues[0].Code != domain.CodeDesignationMismatch || rep.Issues[0].MsgID != domain.MsgEditAddress {
					t.Fatalf("%s, dry=%v, %+v, %v", body, dry, rep, err)
				}
			}
		}
	}
	for _, name := range []string{"2N3904", "C1815", "2SC1815"} {
		card, ok, err := app.Services().Devices.Get(ctx, domain.KindTransistor, name)
		if err != nil || !ok || card.Version != 1 || len(card.Manufacturers) != 1 || card.Manufacturers[0] != "X" {
			t.Fatalf("%s изменился %+v, %v", name, card, err)
		}
	}

	const explicit = `{"transistors":[
		{"name":"2N3904","system":"other","manufacturers_remove":null},
		{"name":"C1815","system":"other","manufacturers_remove":["X"]}
	]}`
	if rep, err := imp.Import(ctx, strings.NewReader(explicit), "explicit.json", false); err != nil || rep.Skipped != 1 || rep.Updated != 1 {
		t.Fatalf("явная система %+v, %v", rep, err)
	}
	card, ok, err := app.Services().Devices.Get(ctx, domain.KindTransistor, "C1815")
	if err != nil || !ok || card.Version != 2 || len(card.Manufacturers) != 0 {
		t.Fatalf("C1815 не изменился %+v, %v", card, err)
	}
}
