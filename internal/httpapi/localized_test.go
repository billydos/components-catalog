package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/internal/service"
)

// TestLocalizedAttributes — локализуемые значения (D14): простая строка —
// значение без языка (язык подсказывается по алфавиту), объект «код
// языка → текст» — варианты по языкам (выбор по Accept-Language, откат на
// en и первый доступный, text_langs — все варианты); фильтр совпадает с
// текстом любого языка; колонка поиска — вариант по локали; названия
// enum-значений (value_name); нарушения формы — 422.
func TestLocalizedAttributes(t *testing.T) {
	_, srv := newTestAPI(t, Config{})
	get := func(path, lang string) (int, string) {
		t.Helper()
		resp := rawRequest(t, srv, http.MethodGet, path, nil,
			map[string]string{"Accept-Language": lang})
		defer resp.Body.Close() //nolint:errcheck — тестовое соединение
		return resp.StatusCode, readAll(t, resp.Body)
	}
	attrOf := func(attrs []cardAttrJSON, code string) cardAttrJSON {
		t.Helper()
		for _, a := range attrs {
			if a.Code == code {
				return a
			}
		}
		t.Fatalf("атрибут %s отсутствует: %+v", code, attrs)
		return cardAttrJSON{}
	}

	// Прежний формат: простая строка — значение без объявленного языка;
	// язык подсказывается по алфавиту, вариантов по языкам нет.
	// System other не определяет класс по обозначению — запись адресуется
	// PUT с классом в пути.
	status, body, _ := do(t, srv, http.MethodPut, apiPrefix+"/components/transistor/"+esc("МП39"),
		`{"name":"МП39","system":"other","attributes":{"description":"низкочастотный"},
			"parameters":[{"parameter":"hfe","min":20,"max":50,"Vce":5,"Ic":5}]}`)
	if status != http.StatusOK {
		t.Fatalf("статус: %d, тело %s", status, body)
	}
	if resp := decode[upsertResponseJSON](t, body); resp.Outcome != string(service.OutcomeAdded) {
		t.Fatalf("исход создания: %+v", resp.Outcome)
	}
	created := attrOf(decode[upsertResponseJSON](t, body).Card.Attributes, "description")
	if *created.Text != "низкочастотный" || created.Lang != "ru" || created.TextLangs != nil {
		t.Fatalf("простая форма: %+v", created)
	}

	// Варианты по языкам — PUT той же записи (секция заменяется целиком).
	status, body, _ = do(t, srv, http.MethodPut, apiPrefix+"/components/transistor/"+esc("МП39"),
		`{"name":"МП39","system":"other","attributes":{
				"description":{"ru":"низкочастотный","en":"low-frequency"},
				"notes":{"ru":["заметка один","заметка два"],"en":["note one"]}},
			"parameters":[{"parameter":"hfe","min":20,"max":50,"Vce":5,"Ic":5}]}`)
	if status != http.StatusOK {
		t.Fatalf("put: %d, тело %s", status, body)
	}
	cardPath := apiPrefix + "/components/transistor/" + esc("МП39")
	for lang, want := range map[string]string{
		"en": "low-frequency", "ru": "низкочастотный", "de": "low-frequency",
	} {
		status, body = get(cardPath, lang)
		if status != http.StatusOK {
			t.Fatalf("get %s: %d", lang, status)
		}
		card := decode[cardJSON](t, body)
		desc := attrOf(card.Attributes, "description")
		if *desc.Text != want {
			t.Fatalf("description (%s): %+v, ожидался %q", lang, desc, want)
		}
		// de — локаль вне реестра: переговоры дают en.
		if wantLang := map[string]string{"en": "en", "ru": "ru", "de": "en"}[lang]; desc.Lang != wantLang {
			t.Fatalf("description (%s): lang %q, ожидался %q", lang, desc.Lang, wantLang)
		}
		if desc.TextLangs["ru"] != "низкочастотный" || desc.TextLangs["en"] != "low-frequency" ||
			len(desc.TextLangs) != 2 {
			t.Fatalf("text_langs (%s): %+v", lang, desc.TextLangs)
		}
		notes := attrOf(card.Attributes, "notes")
		if (lang == "ru" && !slices.Equal(notes.Texts, []string{"заметка один", "заметка два"})) ||
			(lang != "ru" && !slices.Equal(notes.Texts, []string{"note one"})) {
			t.Fatalf("notes (%s): %+v", lang, notes)
		}
	}

	// Фильтр атрибута совпадает с текстом любого языка; колонка значений —
	// вариант по локали с языком.
	for _, c := range []struct{ attr, text string }{
		{"description", "low-frequency"}, {"description", "низкочастотный"},
		{"notes", "note one"}, {"notes", "заметка два"},
	} {
		status, body = get(apiPrefix+"/components?kind=transistor&attr."+c.attr+"="+url.QueryEscape(c.text), "en")
		if status != http.StatusOK {
			t.Fatalf("фильтр %s=%q: %d", c.attr, c.text, status)
		}
		if page := decode[searchPageJSON](t, body); page.Total != 1 {
			t.Fatalf("фильтр %s=%q: total %d, ожидался 1", c.attr, c.text, page.Total)
		}
	}
	status, body = get(apiPrefix+"/components?kind=transistor&attr.description=high-frequency", "en")
	if page := decode[searchPageJSON](t, body); status != http.StatusOK || page.Total != 0 {
		t.Fatalf("фильтр без совпадений: %d %+v", status, page)
	}
	status, body = get(apiPrefix+"/components?kind=transistor&values=attr.description", "ru")
	if status != http.StatusOK {
		t.Fatalf("колонка: %d", status)
	}
	page := decode[searchPageJSON](t, body)
	var column *cardValueJSON
	for i := range page.Items {
		if page.Items[i].Designation == "МП39" {
			column = &page.Items[i].Values[0]
		}
	}
	if column == nil || column.Text == nil || *column.Text != "низкочастотный" || column.Lang != "ru" {
		t.Fatalf("колонка description: %+v", column)
	}

	// Название enum-значения: text — код, value_name — по локали; язык
	// enum-значению не приписывается (нотация).
	status, body, _ = do(t, srv, http.MethodPut, apiPrefix+"/components/resistor/"+esc("С1-4"),
		`{"name":"С1-4","system":"other","attributes":{"functionalChar":"А"}}`)
	if status != http.StatusOK {
		t.Fatalf("статус: %d, тело %s", status, body)
	}
	for lang, want := range map[string]string{"en": "linear", "ru": "линейная"} {
		status, body = get(apiPrefix+"/components/resistor/"+esc("С1-4"), lang)
		if status != http.StatusOK {
			t.Fatalf("get %s: %d", lang, status)
		}
		fc := attrOf(decode[cardJSON](t, body).Attributes, "functionalChar")
		if *fc.Text != "А" || fc.ValueName != want || fc.Lang != "" {
			t.Fatalf("functionalChar (%s): %+v, ожидалось %q", lang, fc, want)
		}
	}

	// Нарушения формы — 422.
	status, _, eb := do(t, srv, http.MethodPut, apiPrefix+"/components/transistor/"+esc("МП40"),
		`{"name":"МП40","system":"other","attributes":{"description":{"de":"x"}}}`)
	wantError(t, status, eb, http.StatusUnprocessableEntity, "validation_failed",
		"attribute «description»: unknown language code «de»")
	status, _, eb = do(t, srv, http.MethodPut, apiPrefix+"/components/transistor/"+esc("МП41"),
		`{"name":"МП41","system":"other","attributes":{"notes":{"ru":"текстом"}}}`)
	wantError(t, status, eb, http.StatusUnprocessableEntity, "validation_failed",
		"attribute «notes»: a list of text items is expected for language «ru»")
}

// TestCatalogStoredNames — хранимые названия каталога (D14, D15): код,
// введённый данными, читается с названием по локали из данных снимка;
// новый код без названия на en — проблема импорта; фильтр category
// канонизируется по хранимому названию; ETag поиска учитывает
// catalog_revision (строки поиска несут названия каталога).
func TestCatalogStoredNames(t *testing.T) {
	_, srv := newTestAPI(t, Config{})
	getLang := func(path, lang string) (int, string, string) {
		t.Helper()
		resp := rawRequest(t, srv, http.MethodGet, path, nil,
			map[string]string{"Accept-Language": lang})
		defer resp.Body.Close() //nolint:errcheck — тестовое соединение
		return resp.StatusCode, readAll(t, resp.Body), resp.Header.Get("ETag")
	}

	status, body, _ := doImport(t, srv, "", "application/json",
		`{"catalog":{
			"parameters":[{"code":"rth","group":"electrical","value_type":"at_most","unit":"degC_per_W",
				"name":{"en":"thermal resistance","ru":"тепловое сопротивление"}}],
			"categories":[{"code":"automotive","name":{"en":"automotive","ru":"автомобильный"}}]
		}}`)
	if status != http.StatusOK {
		t.Fatalf("импорт: %d, тело %s", status, body)
	}
	if rep := decode[importReportJSON](t, body); !rep.CatalogApplied || len(rep.Issues) != 0 {
		t.Fatalf("отчёт: %+v", rep)
	}
	// Новый код без названия на en — проблема корневого уровня, каталог
	// не применяется.
	status, body, _ = doImport(t, srv, "", "application/json",
		`{"catalog":{"parameters":[{"code":"unnamed","group":"electrical","value_type":"at_most"}]}}`)
	if rep := decode[importReportJSON](t, body); status != http.StatusOK || rep.CatalogApplied ||
		len(rep.Issues) != 1 || !strings.Contains(rep.Issues[0].Message, "requires a name in English") {
		t.Fatalf("отчёт без name.en: %s", body)
	}

	// /catalog — названия по локали из данных снимка (сид и введённые
	// коды); value_names enum-значений.
	for lang, want := range map[string][2]string{
		"en": {"thermal resistance", "automotive"},
		"ru": {"тепловое сопротивление", "автомобильный"},
	} {
		status, body, _ := getLang(apiPrefix+"/catalog", lang)
		if status != http.StatusOK {
			t.Fatalf("catalog %s: %d", lang, status)
		}
		cat := decode[catalogSnapshotJSON](t, body)
		var paramOK, catOK bool
		for _, p := range cat.Parameters {
			if p.Code == "rth" {
				paramOK = p.Name == want[0]
			}
		}
		for _, c := range cat.Dictionaries.Category {
			if c.Code == "automotive" {
				catOK = c.Name == want[1]
			}
		}
		if !paramOK || !catOK {
			t.Fatalf("названия (%s): параметр %v, категория %v", lang, paramOK, catOK)
		}
		seedName := map[string]string{
			"en": "static current transfer ratio h21E",
			"ru": "статический коэффициент передачи тока h21э",
		}[lang]
		for _, p := range cat.Parameters {
			// Название кода сида — данные сида в снимке.
			if p.Code == "hfe" && p.Name != seedName {
				t.Fatalf("название кода сида (%s): %q", lang, p.Name)
			}
		}
		if lang == "ru" {
			var reed string
			for _, a := range cat.Attributes {
				if a.Code == "relayType" {
					reed = a.ValueNames["reed"]
				}
			}
			if reed != "герконовое" {
				t.Fatalf("value_names relayType.reed = %q", reed)
			}
		}
	}

	// Фильтр category по хранимому названию и по коду.
	status, body, _ = do(t, srv, http.MethodPut, apiPrefix+"/components/resistor/"+esc("С1-4"),
		`{"name":"С1-4","system":"other","fields":{"category":"automotive"},
			"parameters":[{"parameter":"Rnom","min":1,"max":10}]}`)
	if status != http.StatusOK {
		t.Fatalf("статус: %d, тело %s", status, body)
	}
	for _, value := range []string{"automotive", "автомобильный"} {
		resp := rawRequest(t, srv, http.MethodGet,
			apiPrefix+"/components?kind=resistor&category="+url.QueryEscape(value), nil,
			map[string]string{"Accept-Language": "ru"})
		page := decode[searchPageJSON](t, readAll(t, resp.Body))
		resp.Body.Close() //nolint:errcheck — тестовое соединение
		if resp.StatusCode != http.StatusOK || page.Total != 1 {
			t.Fatalf("фильтр category=%q: %d %+v", value, resp.StatusCode, page)
		}
	}

	// ETag поиска меняется при смене каталога (названия в строках поиска),
	// даже без изменения данных записей.
	searchPath := apiPrefix + "/components?kind=resistor"
	_, _, etagBefore := getLang(searchPath, "en")
	status, body, _ = doImport(t, srv, "", "application/json",
		`{"catalog":{"parameters":[{"code":"rth","group":"electrical","value_type":"at_most","unit":"degC_per_W",
			"name":{"en":"junction-to-ambient thermal resistance","ru":"тепловое сопротивление переход-среда"}}]}}`)
	if rep := decode[importReportJSON](t, body); status != http.StatusOK || !rep.CatalogApplied {
		t.Fatalf("переименование: %s", body)
	}
	_, _, etagAfter := getLang(searchPath, "en")
	if etagBefore == "" || etagBefore == etagAfter {
		t.Fatalf("ETag поиска не учёл смену каталога: %q → %q", etagBefore, etagAfter)
	}
}

// У каждого исполнения свой набор языков. Выбор языка предшествует
// удалению повторов, а фильтр сохраняет ведущие нули обозначения.
func TestSearchVariantLanguages(t *testing.T) {
	_, srv := newTestAPI(t, Config{})
	status, body, _ := do(t, srv, http.MethodPut, apiPrefix+"/components/capacitor/"+esc("К50-35"),
		`{"name":"К50-35","variants":[
 {"label":"25 V","parameters":[{"parameter":"Vnom","value":25},{"parameter":"Cnom","min":100,"max":200}],
 "attributes":{"package":{"ru":"Банка"},"notes":{"en":["one","two"]}}},
 {"label":"50 V","parameters":[{"parameter":"Vnom","value":50},{"parameter":"Cnom","min":100,"max":200}],
 "attributes":{"package":{"en":"0603"},"notes":{"ru":["два"],"en":["two","three"]}}},
 {"label":"100 V","parameters":[{"parameter":"Vnom","value":100},{"parameter":"Cnom","min":100,"max":200}],
 "attributes":{"package":"TO-220","notes":{"en":["four"]}}}]}`)
	if status != http.StatusOK {
		t.Fatalf("запись: %d %s", status, body)
	}
	for _, tc := range []struct{ lang, notes, notesLang string }{
		{"en", "one; two; three; four", "en"},
		{"ru", "one; two; два; four", ""},
	} {
		path := apiPrefix + "/components?kind=capacitor&attr.package=0603&values=attr.package&values=attr.notes"
		resp := rawRequest(t, srv, http.MethodGet, path, nil, map[string]string{"Accept-Language": tc.lang})
		body := readAll(t, resp.Body)
		resp.Body.Close() //nolint:errcheck — тестовое соединение
		page := decode[searchPageJSON](t, body)
		if resp.StatusCode != http.StatusOK || len(page.Items) != 1 || len(page.Items[0].Values) != 2 {
			t.Fatalf("%s: %s", tc.lang, body)
		}
		values := page.Items[0].Values
		if values[0].Text == nil || *values[0].Text != "Банка; 0603; TO-220" || values[0].Lang != "" ||
			values[1].Text == nil || *values[1].Text != tc.notes || values[1].Lang != tc.notesLang {
			t.Errorf("%s: %s", tc.lang, body)
		}
	}
	status, body, _ = do(t, srv, http.MethodGet, apiPrefix+"/components?attr.package=603", "")
	if status != http.StatusOK || decode[searchPageJSON](t, body).Total != 0 {
		t.Errorf("потеряны ведущие нули: %s", body)
	}
}

func TestAmbiguousCategory(t *testing.T) {
	_, srv := newTestAPI(t, Config{})
	status, body, _ := doImport(t, srv, "", "application/json", `{"catalog":{"categories":[
 {"code":"testA","name":{"en":"A","ru":"Общая"}},{"code":"testB","name":{"en":"B","ru":"Общая"}}]}}`)
	if status != http.StatusOK || !decode[importReportJSON](t, body).CatalogApplied {
		t.Fatal(body)
	}
	status, _, eb := do(t, srv, http.MethodGet, apiPrefix+"/components?category="+url.QueryEscape("Общая"), "")
	wantError(t, status, eb, http.StatusBadRequest, "validation_failed", "filter category: name «Общая» is ambiguous, specify one of the codes testA, testB")
	status, body, _ = do(t, srv, http.MethodGet, apiPrefix+"/components?category=testB", "")
	if status != http.StatusOK {
		t.Fatal(body)
	}
}

// Конкурентный импорт между чтением ревизий и построением страницы
// не меняет ни её название, ни ETag. Следующий запрос видит оба изменения.
func TestETagUsesRenderedRevision(t *testing.T) {
	ctx := t.Context()
	app, err := service.Open(ctx, service.Config{Dialect: "sqlite", DSN: filepath.Join(t.TempDir(), "catalog.db"), EnsureCreated: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close() //nolint:errcheck — временная база
	seedDevices(t, app)
	api := New(app, Config{})
	req := httptest.NewRequest(http.MethodGet, apiPrefix+"/components?kind=transistor&values=attr.structure", nil)
	values := req.URL.Query()
	c, d, err := app.Revisions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	oldTag := searchETag(c, d, values, i18n.En)
	rec := httptest.NewRecorder()
	api.serveVersioned(&responseWriter{ResponseWriter: rec}, req, func(view *service.ReadView) (string, any, error) {
		def, ok := view.Snapshot.Attribute("structure")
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
			t.Fatalf("переименование: %v", err)
		}
		q, err := parseSearchQuery(values, view.Snapshot)
		if err != nil {
			t.Fatal(err)
		}
		page, err := view.Search(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return searchETag(view.Snapshot.Revision, view.DataRevision, values, i18n.En), searchPageToJSON(newNames(view.Snapshot, i18n.En), q.Values, page), nil
	})
	if rec.Header().Get("ETag") != oldTag || !strings.Contains(rec.Body.String(), `"parameter":"structure"`) || strings.Contains(rec.Body.String(), "new structure") {
		t.Fatalf("исходный ответ: %s %s", rec.Header().Get("ETag"), rec.Body.String())
	}
	req.Header.Set("If-None-Match", oldTag)
	rec = httptest.NewRecorder()
	api.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != searchETag(c+1, d, values, i18n.En) || !strings.Contains(rec.Body.String(), "new structure") {
		t.Fatalf("обновлённый ответ: %s %s", rec.Header().Get("ETag"), rec.Body.String())
	}
}
