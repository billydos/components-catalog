package httpapi

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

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
