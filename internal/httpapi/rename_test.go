package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/service"
)

func TestRename(t *testing.T) {
	_, srv := newTestAPI(t, Config{})
	const old = "ЭП328А-2"
	path := apiPrefix + "/components/transistor/" + esc(old)
	put := func(body string) cardJSON {
		t.Helper()
		status, data, _ := do(t, srv, http.MethodPut, path, body)
		if status != http.StatusOK {
			t.Fatalf("PUT: %d %s", status, data)
		}
		return decode[upsertResponseJSON](t, data).Card
	}
	const original = `{"name":"ЭП328А-2","system":"other","manufacturers":["А"]}`
	card := put(original)
	if card.Version != 1 || put(original).Version != 1 {
		t.Fatal("неверная начальная версия или изменение при Skipped")
	}
	updated := put(`{"name":"ЭП328А-2","system":"other","manufacturers":["Б"]}`)
	if updated.Version != 2 {
		t.Fatalf("версия после PUT: %d", updated.Version)
	}
	byID := fmt.Sprintf("%s/components/id/%d", apiPrefix, card.ID)
	base := byID + "/rename?kind=transistor&designation=" + url.QueryEscape(old)
	endpoint := base + "&version=2"
	const body = `{"name":"3п328а-2","system":"gost","manufacturers":["В"],"attributes":null}`
	readFeed := func() string {
		t.Helper()
		_, data, _ := do(t, srv, http.MethodGet, apiPrefix+"/changes", "")
		return data
	}
	feed := readFeed()
	for _, tc := range []struct {
		label, path, body string
		status            int
		code              domain.Code
	}{
		{"отсутствует версия", base, body, 400, domain.CodeValidationFailed},
		{"повтор версии", endpoint + "&version=3", body, 400, domain.CodeValidationFailed},
		{"overwrite", endpoint + "&overwrite=true", body, 400, domain.CodeValidationFailed},
		{"нет ID", strings.Replace(endpoint, byID, apiPrefix+"/components/id/99999", 1), body, 404, domain.CodeNotFound},
		{"иной ID", strings.Replace(endpoint, byID, apiPrefix+"/components/id/1", 1), body, 409, domain.CodeRecordConflict},
		{"старое имя", strings.Replace(endpoint, url.QueryEscape(old), "BC547B", 1), body, 409, domain.CodeRecordConflict},
		{"устаревшая версия", base + "&version=1", body, 409, domain.CodeRecordConflict},
		{"занято", endpoint, `{"name":"bc547b","manufacturers":[]}`, 409, domain.CodeAlreadyExists},
		{"тот же адрес", endpoint, original, 422, domain.CodeValidationFailed},
		{"неизвестный аналог", endpoint, `{"name":"3П328А-2","analogs":["MISSING"]}`, 422, domain.CodeUnknownAnalog},
	} {
		t.Run(tc.label, func(t *testing.T) {
			status, data, eb := do(t, srv, http.MethodPost, tc.path, tc.body)
			if status != tc.status || eb.Code != string(tc.code) {
				t.Fatalf("ответ: %d %s", status, data)
			}
		})
	}
	if readFeed() != feed {
		t.Fatal("ошибки изменили поток")
	}
	status, data, _ := do(t, srv, http.MethodPost, endpoint, body)
	if status != 200 {
		t.Fatalf("переименование: %d %s", status, data)
	}
	result := decode[renameResponseJSON](t, data)
	got := result.Card
	if result.PreviousDesignation != old || got.Kind != "transistor" || got.ID != card.ID || got.Version != 3 ||
		got.Designation != "3П328А-2" || got.System != "gost" || len(got.Manufacturers) != 1 || got.Manufacturers[0] != "В" {
		t.Fatalf("результат: %s", data)
	}
	if status, _, _ := do(t, srv, http.MethodGet, path, ""); status != 404 {
		t.Fatalf("старый адрес: %d", status)
	}
	if status, data, _ := do(t, srv, http.MethodGet, byID, ""); status != 200 || decode[cardJSON](t, data).Version != got.Version {
		t.Fatalf("чтение по ID: %d %s", status, data)
	}
	if status, data, eb := do(t, srv, http.MethodPost, endpoint, body); status != 409 || eb.Code != string(domain.CodeRecordConflict) {
		t.Fatalf("повтор: %d %s", status, data)
	}
	changes := decode[changesResponseJSON](t, readFeed())
	if len(changes.Events) != len(decode[changesResponseJSON](t, feed).Events)+1 {
		t.Fatalf("события: %+v", changes)
	}
	if ev := changes.Events[len(changes.Events)-1]; ev.Op != "updated" || ev.DeviceID != card.ID || ev.PreviousDesignation != old || ev.Designation != got.Designation {
		t.Fatalf("событие: %+v", ev)
	}
}

func TestRenameSlashAndLocalizedConflict(t *testing.T) {
	app, srv := newTestAPI(t, Config{})
	const old = "M39003/04-0003"
	svc := app.Services().Devices
	if _, err := svc.Create(t.Context(), service.DeviceInput{Kind: domain.KindCapacitor, System: domain.SystemOther, Name: old}); err != nil {
		t.Fatal(err)
	}
	card, ok, err := svc.Get(t.Context(), domain.KindCapacitor, old)
	if err != nil || !ok {
		t.Fatalf("исходная карточка: %v", err)
	}
	path := fmt.Sprintf("%s/components/id/%d/rename?kind=capacitor&designation=%s&version=%d",
		apiPrefix, card.ID, url.QueryEscape(old), card.Version)
	const body = `{"name":"M39003/04-0004","system":"other"}`
	status, data, _ := do(t, srv, http.MethodPost, path, body)
	if status != http.StatusOK || decode[renameResponseJSON](t, data).PreviousDesignation != old {
		t.Fatalf("переименование: %d %s", status, data)
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Accept-Language", "ru")
	resp := httptest.NewRecorder()
	srv.Config.Handler.ServeHTTP(resp, req)
	conflict := decode[errorBody](t, resp.Body.String())
	if resp.Code != http.StatusConflict || conflict.Code != string(domain.CodeRecordConflict) ||
		!strings.Contains(conflict.Message, "версия записи") {
		t.Fatalf("повтор: %d %+v", resp.Code, conflict)
	}
}

func TestPutChecksParsedAddress(t *testing.T) {
	app, srv := newTestAPI(t, Config{})
	svc := app.Services().Devices
	for _, name := range []string{"C1815", "2SC1815"} {
		if _, err := svc.Create(t.Context(), service.DeviceInput{Kind: domain.KindTransistor, Name: name, System: domain.SystemOther}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"C1815", "2SC1815"} {
		status, body, problem := do(t, srv, http.MethodPut, apiPrefix+"/components/transistor/"+name,
			`{"name":"C1815","system":"jis","manufacturers":["Bravo"]}`)
		if status != http.StatusUnprocessableEntity || problem.Code != string(domain.CodeDesignationMismatch) {
			t.Fatalf("PUT %s: %d %s", name, status, body)
		}
	}
	for _, name := range []string{"C1815", "2SC1815"} {
		card, ok, err := svc.Get(t.Context(), domain.KindTransistor, name)
		if err != nil || !ok || card.Version != 1 || len(card.Manufacturers) != 0 {
			t.Fatalf("%s: %+v, %v", name, card, err)
		}
	}
}

type renameBody struct {
	io.Reader
	beforeRead func()
}

func (body *renameBody) Read(buf []byte) (int, error) {
	if body.beforeRead != nil {
		body.beforeRead()
		body.beforeRead = nil
	}
	return body.Reader.Read(buf)
}

func TestRenameRendersTransactionSnapshot(t *testing.T) {
	app, srv := newTestAPI(t, Config{})
	ctx := t.Context()
	card, found, err := app.Services().Devices.Get(ctx, domain.KindTransistor, "BC547B")
	if err != nil || !found {
		t.Fatalf("BC547B: %v", err)
	}
	url := fmt.Sprintf("%s/components/id/%d/rename?kind=transistor&designation=BC547B&version=%d", apiPrefix, card.ID, card.Version)
	body := &renameBody{
		Reader: strings.NewReader(`{"name":"BC547C","system":null,"fields":null,"attributes":null,"parameters":null,
			"variants":null,"synonyms":null,"sources":null,"analogs":null,"manufacturers":null}`),
		beforeRead: func() {
			snap, err := app.Snapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			def, ok := snap.Attribute("structure")
			if !ok {
				t.Fatal("нет атрибута structure")
			}
			changed, err := app.Services().Catalog.Import(ctx, catalog.Input{
				Attributes: []catalog.AttributeDef{*def},
				Names: map[catalog.NameKey]catalog.Localized{
					catalog.DefinitionName(catalog.NameAttributes, "structure", catalog.NameField): {"en": "new structure"},
				},
			})
			if err != nil || !changed {
				t.Fatalf("обновление каталога: %v", err)
			}
		},
	}
	rec := httptest.NewRecorder()
	srv.Config.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, url, body))
	if rec.Code != http.StatusOK {
		t.Fatalf("ответ: %d %s", rec.Code, rec.Body)
	}
	got := decode[renameResponseJSON](t, rec.Body.String()).Card
	if len(got.Attributes) != 1 || got.Attributes[0].Name != "new structure" || len(got.Groups) == 0 {
		t.Fatalf("карточка: %s", rec.Body)
	}
}
