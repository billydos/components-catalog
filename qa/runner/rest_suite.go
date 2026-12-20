// Сценарии REST: qa/restsrv (минимальный хост /api/v1) поднимается на
// свободном порту ноги прогона, проверки идут через net/http — контракт
// статусов, коды ошибок, ETag/304, CRUD без внешних инструментов.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// restsrvReadyRE — строка готовности restsrv с фактическим адресом
// (порт выбирает сам хост при --addr=127.0.0.1:0).
var restsrvReadyRE = regexp.MustCompile(`restsrv: ready http://(\S+)/api/v1`)

// restSrv — поднятый хост /api/v1: фактический адрес и остановка.
type restSrv struct {
	addr    string
	logPath string
	stop    func()
	stopped chan struct{}
}

// startAPISrv поднимает qa/restsrv на свободном порту против заданной
// базы (dbArgs ноги или отдельная база фазы) и ждёт строку готовности
// с фактическим адресом. Отказ — проверка rest/addr-ветки вызывающего.
func startAPISrv(ctx context.Context, r *report, srv, tmp, logName string, dbArgs []string) (*restSrv, bool) {
	logPath := filepath.Join(tmp, logName)
	logFile, err := os.Create(logPath)
	if err != nil {
		r.check("rest/ready", "restsrv: лог хоста", false, err.Error())
		return nil, false
	}
	srvCmd := exec.Command(srv, append([]string{"--addr=127.0.0.1:0"}, dbArgs...)...)
	srvCmd.Stderr = logFile
	srvCmd.WaitDelay = waitDelay
	if err := srvCmd.Start(); err != nil {
		logFile.Close() //nolint:errcheck — уже отказ запуска
		r.check("rest/ready", "restsrv: запуск хоста", false, err.Error())
		return nil, false
	}
	stopped := make(chan struct{})
	go func() { _ = srvCmd.Wait(); close(stopped) }()
	h := &restSrv{
		logPath: logPath,
		stopped: stopped,
		stop: func() {
			_ = srvCmd.Process.Kill()
			logFile.Close() //nolint:errcheck — лог прочитан до остановки
		},
	}

	// Порт выбирает сам restsrv и печатает фактический адрес строкой
	// готовности — порт никем не освобождается до слушания. Успешный
	// разбор выходит сразу, ранний выход — отмена прогона или падение
	// хоста (маскировку DSN в деталях выполняет граница отчёта — mask.go).
	readyLine := false
	deadline := time.Now().Add(20 * time.Second)
	for !readyLine && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
		case <-stopped:
		case <-time.After(100 * time.Millisecond):
			if data, err := os.ReadFile(logPath); err == nil {
				if m := restsrvReadyRE.FindStringSubmatch(string(data)); m != nil {
					h.addr, readyLine = m[1], true
				}
			}
			continue
		}
		break
	}
	if !r.check("rest/addr", "restsrv: строка готовности — фактический адрес",
		readyLine, tailFile(logPath, 15)...) {
		h.stop()
		<-h.stopped
		return nil, false
	}
	return h, true
}

// shutdown останавливает хост и ждёт выхода процесса: единая точка —
// ждать stopped до Kill нельзя (канал закрывается только после смерти
// процесса).
func (h *restSrv) shutdown() {
	h.stop()
	<-h.stopped
}

// restSuite прогоняет сценарии REST на ноге (база — та же, что у CLI-ноги).
func restSuite(ctx context.Context, r *report, srv, tmp string, l leg) {
	r.section("phase: rest " + l.name)

	h, ok := startAPISrv(ctx, r, srv, tmp, "restsrv-"+l.name+".log", l.dbArgs)
	if !ok {
		return
	}
	defer h.shutdown()

	client := &http.Client{Timeout: requestTimeout}
	cl := restClient{base: "http://" + h.addr + "/api/v1", client: client}

	// Готовность: /kinds отвечает 200 (до 20 с — холодный старт postgres);
	// успешный запрос выходит сразу, ранний выход — отмена прогона или
	// падение хоста.
	ready := false
	deadline := time.Now().Add(20 * time.Second)
	for !ready && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
		case <-h.stopped:
		case <-time.After(100 * time.Millisecond):
			if status, _, _ := cl.do(ctx, http.MethodGet, "/kinds", "", nil); status == http.StatusOK {
				ready = true
			}
			continue
		}
		break
	}
	if !r.check("rest/ready", "restsrv: готовность", ready, tailFile(h.logPath, 15)...) {
		return
	}

	// GET /kinds: 200, классы.
	status, body, _ := cl.do(ctx, http.MethodGet, "/kinds", "", nil)
	r.check("rest/kinds", "GET /kinds: 200, классы",
		status == http.StatusOK && strings.Contains(body, "transistor"),
		detail(status, body)...)

	// GET /catalog: 200, снимок каталога; ETag → 304.
	status, body, hdr := cl.do(ctx, http.MethodGet, "/catalog", "", nil)
	r.check("rest/catalog", "GET /catalog: 200, снимок каталога",
		status == http.StatusOK && strings.Contains(body, `"parameters"`),
		detail(status, body)...)
	etag := hdr.Get("Etag")
	status, _, _ = cl.do(ctx, http.MethodGet, "/catalog", "", map[string]string{"If-None-Match": etag})
	r.check("rest/catalog-etag", "GET /catalog: ETag → 304", status == http.StatusNotModified,
		detail(status, "")...)

	// GET /stats: 200, ревизии.
	status, body, _ = cl.do(ctx, http.MethodGet, "/stats", "", nil)
	r.check("rest/stats", "GET /stats: 200, ревизии",
		status == http.StatusOK && strings.Contains(body, "data_revision"),
		detail(status, body)...)

	// GET /stats?kind=: фасетные агрегаты параметров класса и
	// негативный случай — неизвестный класс.
	status, body, _ = cl.do(ctx, http.MethodGet, "/stats?kind=capacitor", "", nil)
	r.check("rest/stats-kind", "GET /stats?kind=: диапазоны и частоты значений параметров класса",
		status == http.StatusOK && strings.Contains(body, `"parameters"`) &&
			strings.Contains(body, "Vnom"),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet, "/stats?kind=bogus", "", nil)
	r.check("rest/stats-kind-unknown", "GET /stats?kind=: неизвестный класс — 400 validation_failed",
		status == http.StatusBadRequest && strings.Contains(body, "validation_failed"),
		detail(status, body)...)

	// GET /stats?kind=: фасетные агрегаты кэшируются — ETag по ревизиям,
	// классу и локали; If-None-Match → 304 до агрегатного чтения.
	_, _, hdr = cl.do(ctx, http.MethodGet, "/stats?kind=capacitor", "", nil)
	status, _, _ = cl.do(ctx, http.MethodGet, "/stats?kind=capacitor", "",
		map[string]string{"If-None-Match": hdr.Get("Etag")})
	r.check("rest/stats-kind-etag", "GET /stats?kind=: ETag → 304",
		status == http.StatusNotModified, detail(status, "")...)

	// GET /components: поиск с фильтрами и ETag → 304.
	status, body, _ = cl.do(ctx, http.MethodGet,
		"/components?kind=capacitor&"+url.Values{"q": {"К50"}}.Encode(), "", nil)
	r.check("rest/components-search", "GET /components: поиск с фильтрами",
		status == http.StatusOK && strings.Contains(body, "К50-35"),
		detail(status, body)...)
	_, _, hdr = cl.do(ctx, http.MethodGet, "/components?kind=capacitor", "", nil)
	status, _, _ = cl.do(ctx, http.MethodGet, "/components?kind=capacitor", "", map[string]string{"If-None-Match": hdr.Get("Etag")})
	r.check("rest/components-etag", "GET /components: ETag → 304",
		status == http.StatusNotModified, detail(status, "")...)

	// GET /components: параметрический фильтр и негативные случаи
	// (400 unknown_parameter / validation_failed).
	status, body, _ = cl.do(ctx, http.MethodGet, "/components?kind=transistor&par.hfe.min=50", "", nil)
	r.check("rest/components-parfilter", "GET /components: параметрический фильтр",
		status == http.StatusOK, detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet, "/components?kind=transistor&par.bogus.min=1", "", nil)
	r.check("rest/components-unknown-par", "GET /components: неизвестный параметр — 400, код unknown_parameter",
		status == http.StatusBadRequest && strings.Contains(body, "unknown_parameter"),
		detail(status, body)...)

	// GET /components: сортировка по числовому параметру и
	// негативные случаи — неприменимый к классу параметр, неизвестный ключ.
	status, body, _ = cl.do(ctx, http.MethodGet, "/components?kind=transistor&sort=-hfe", "", nil)
	r.check("rest/components-paramsort", "GET /components: сортировка по числовому параметру",
		status == http.StatusOK && strings.Contains(body, `"total":`),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet, "/components?kind=transistor&sort=Rnom", "", nil)
	r.check("rest/components-paramsort-na",
		"GET /components: сортировка по неприменимому параметру — 400 parameter_not_applicable",
		status == http.StatusBadRequest && strings.Contains(body, "parameter_not_applicable"),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet, "/components?sort=bogus", "", nil)
	r.check("rest/components-paramsort-unknown",
		"GET /components: неизвестный ключ сортировки — 400 validation_failed",
		status == http.StatusBadRequest && strings.Contains(body, "validation_failed"),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet, "/components?kind=transistor&bogus=1", "", nil)
	r.check("rest/components-unknown-key", "GET /components: неизвестный ключ запроса — 400, код validation_failed",
		status == http.StatusBadRequest && strings.Contains(body, "validation_failed"),
		detail(status, body)...)

	// GET /catalog: словари значений словарных полей обозначения —
	// состав мультивыборных фильтров (коды и названия по локали).
	status, body, _ = cl.do(ctx, http.MethodGet, "/catalog", "", nil)
	r.check("rest/catalog-dicts", "GET /catalog: словари значений словарных полей",
		status == http.StatusOK && strings.Contains(body, `"dictionaries"`) &&
			strings.Contains(body, `"gaas"`) && strings.Contains(body, "bipolar transistor"),
		detail(status, body)...)

	// GET /components: мультивыбор словарного фильтра — повторяемый
	// параметр, семантика ИЛИ внутри поля (германий и кремний вместе);
	// дубликат значения — 400.
	status, body, _ = cl.do(ctx, http.MethodGet, "/components?material=ge&material=si", "", nil)
	r.check("rest/components-dictmulti", "GET /components: мультивыбор словарного фильтра — семантика ИЛИ",
		status == http.StatusOK && strings.Contains(body, "ГТ109Г") &&
			strings.Contains(body, "КТ315Б"),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet, "/components?material=ge&material=ge", "", nil)
	r.check("rest/components-dictmulti-dup",
		"GET /components: дубликат значения словарного фильтра — 400 validation_failed",
		status == http.StatusBadRequest && strings.Contains(body, "validation_failed"),
		detail(status, body)...)

	// GET /components: колонки значений строк поиска — повторяемый
	// параметр values: вариантные численные К50-35 агрегируются границами
	// (Vnom 6.3…315), атрибут — текстом (spec К50-35); негативные случаи —
	// логический атрибут и неизвестный код.
	status, body, _ = cl.do(ctx, http.MethodGet,
		"/components?kind=capacitor&values=Vnom&values=attr.spec", "", nil)
	r.check("rest/components-values", "GET /components: колонки значений — параметры и атрибуты",
		status == http.StatusOK && strings.Contains(body, `"parameter":"Vnom"`) &&
			strings.Contains(body, `"min":6.3`) && strings.Contains(body, `"max":315`) &&
			strings.Contains(body, "ОЖ0.464.214ТУ"),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet, "/components?values=attr.polarized", "", nil)
	r.check("rest/components-values-bool",
		"GET /components: values=bool-атрибут — 400 validation_failed",
		status == http.StatusBadRequest && strings.Contains(body, "validation_failed"),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet, "/components?values=bogus", "", nil)
	r.check("rest/components-values-unknown",
		"GET /components: values=неизвестный код — 400 unknown_parameter",
		status == http.StatusBadRequest && strings.Contains(body, "unknown_parameter"),
		detail(status, body)...)

	// Карточка по ключу (с исполнениями) и по стабильному id.
	status, body, _ = cl.do(ctx, http.MethodGet,
		"/components/capacitor/"+url.PathEscape("К50-35"), "", nil)
	r.check("rest/card", "GET /components/{kind}/{designation}: карточка с исполнениями",
		status == http.StatusOK && strings.Contains(body, `"variants"`),
		detail(status, body)...)
	id := searchFirstID(ctx, cl)
	if id == "" {
		r.check("rest/card-by-id", "GET /components/id/{id}: карточка по стабильному id",
			false, "не найден id записи поиска")
	} else {
		status, body, _ = cl.do(ctx, http.MethodGet, "/components/id/"+id, "", nil)
		r.check("rest/card-by-id", "GET /components/id/{id}: карточка по стабильному id",
			status == http.StatusOK, detail(status, body)...)
		// Фильтр по набору id — повторяемый параметр: выдача
		// следует порядку передачи, дырка — отсутствие строки, дубликат
		// значения — 400.
		status, body, _ = cl.do(ctx, http.MethodGet,
			"/components?id="+id+"&id=1099511627776", "", nil)
		r.check("rest/components-idfilter",
			"GET /components: фильтр по набору id — повторяемый параметр",
			status == http.StatusOK && strings.Contains(body, `"total":1,`),
			detail(status, body)...)
		status, body, _ = cl.do(ctx, http.MethodGet,
			"/components?id="+id+"&id="+id, "", nil)
		r.check("rest/components-idfilter-dup", "GET /components: дубликат значения id — 400 validation_failed",
			status == http.StatusBadRequest && strings.Contains(body, "validation_failed"),
			detail(status, body)...)
	}

	// CRUD: создание 201 Added, повтор 409 already_exists, PUT секций 200,
	// несовпадение обозначения 422, DELETE 204, после удаления 404.
	cl.do(ctx, http.MethodDelete, "/components/transistor/2N9013", "", nil) // остаток прошлого прогона
	status, body, _ = cl.do(ctx, http.MethodPost, "/components", `{"name":"2N9013"}`, nil)
	r.check("rest/post-create", "POST /components: создание — 201 Added",
		status == http.StatusCreated && strings.Contains(body, "Added"),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodPost, "/components", `{"name":"2N9013"}`, nil)
	r.check("rest/post-duplicate", "POST /components: повторное создание — 409 already_exists",
		status == http.StatusConflict && strings.Contains(body, "already_exists"),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodPut, "/components/transistor/2N9013",
		`{"name":"2N9013","attributes":{"package":"TO-18"}}`, nil)
	r.check("rest/put-sections", "PUT /components: семантика секций — 200, секция применена",
		status == http.StatusOK && strings.Contains(body, "TO-18"),
		detail(status, body)...)
	// ltext_list (notes): заметки массивом — карточка возвращает texts,
	// фильтр attr.notes — равенство элементу, колонка values — строкой.
	status, body, _ = cl.do(ctx, http.MethodPut, "/components/transistor/2N9013",
		`{"name":"2N9013","attributes":{"notes":["заметка один","заметка два"]}}`, nil)
	r.check("rest/put-textlist", "PUT /components: text_list (notes) — 200, массив texts",
		status == http.StatusOK && strings.Contains(body, `"texts":["заметка один","заметка два"]`),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet,
		"/components?kind=transistor&attr.notes="+url.QueryEscape("заметка два")+"&values=attr.notes", "", nil)
	r.check("rest/textlist-filter-values", "GET /components: фильтр attr.notes по элементу, колонка — строкой",
		status == http.StatusOK && strings.Contains(body, "заметка один; заметка два"),
		detail(status, body)...)
	// Атрибуты исполнений (план 03 §7): создание с вариантами и атрибутами,
	// карточка несёт attributes внутри исполнения, фильтр attr. и колонка
	// values — по вариантным значениям.
	cl.do(ctx, http.MethodDelete, "/components/resistor/"+url.PathEscape("С2-44"), "", nil) // остаток прошлого прогона
	status, body, _ = cl.do(ctx, http.MethodPost, "/components", `{
		"name":"С2-44","system":"gost",
		"variants":[
			{"label":"0.125 Вт","attributes":{"package":"минидип"},"ratings":[{"parameter":"Pnom","value":0.125}]},
			{"label":"0.25 Вт","attributes":{"package":"плоский"},"ratings":[{"parameter":"Pnom","value":0.25}]}
		]}`, nil)
	r.check("rest/post-variant-attrs", "POST /components: атрибуты исполнений — 201 Added",
		status == http.StatusCreated && strings.Contains(body, "Added"),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet,
		"/components/resistor/"+url.PathEscape("С2-44"), "", nil)
	r.check("rest/get-variant-attrs", "GET карточка: attributes внутри исполнения",
		status == http.StatusOK && strings.Contains(body, `"package"`) &&
			strings.Contains(body, `"плоский"`),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet,
		"/components?kind=resistor&attr.package="+url.QueryEscape("плоский")+
			"&values=attr.package", "", nil)
	r.check("rest/variant-attrs-filter-values",
		"GET /components: фильтр attr. по значению исполнения, колонка — строкой значений исполнений",
		status == http.StatusOK && strings.Contains(body, `"total":1,`) &&
			strings.Contains(body, "минидип; плоский"),
		detail(status, body)...)
	cl.do(ctx, http.MethodDelete, "/components/resistor/"+url.PathEscape("С2-44"), "", nil)
	status, body, _ = cl.do(ctx, http.MethodPut, "/components/transistor/2N9013",
		`{"name":"2N9014"}`, nil)
	r.check("rest/put-mismatch", "PUT /components: несовпадение обозначения — 422 designation_mismatch",
		status == http.StatusUnprocessableEntity && strings.Contains(body, "designation_mismatch"),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodDelete, "/components/transistor/2N9013", "", nil)
	r.check("rest/delete", "DELETE /components: удаление — 204",
		status == http.StatusNoContent, detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet, "/components/transistor/2N9013", "", nil)
	r.check("rest/get-after-delete", "GET после DELETE — 404",
		status == http.StatusNotFound, detail(status, body)...)

	// Change feed: события CRUD-блока — created/updated/deleted по 2N9013.
	status, body, _ = cl.do(ctx, http.MethodGet, "/changes?limit=1000", "", nil)
	r.check("rest/changes", "GET /changes: поток событий изменений записей",
		status == http.StatusOK && strings.Contains(body, `"deleted"`) &&
			strings.Contains(body, "2N9013"),
		detail(status, body)...)

	// CC-18. Исправление опечатки меняет систему и сохраняет ID.
	status, body, _ = cl.do(ctx, http.MethodPut, "/components/transistor/"+url.PathEscape("ЭП328А-2"),
		`{"name":"ЭП328А-2","system":"other"}`, nil)
	type record struct {
		ID          int64  `json:"id"`
		Version     int64  `json:"version"`
		Designation string `json:"designation"`
		System      string `json:"system"`
	}
	var src, dst struct {
		Card     record `json:"card"`
		Previous string `json:"previous_designation"`
	}
	r.check("rest/rename-source", "PUT создаёт исходную запись для переименования",
		status == http.StatusOK && json.Unmarshal([]byte(body), &src) == nil && src.Card.ID > 0 && src.Card.Version > 0,
		detail(status, body)...)
	rename := fmt.Sprintf("/components/id/%d/rename?kind=transistor&designation=%s&version=%d",
		src.Card.ID, url.QueryEscape(src.Card.Designation), src.Card.Version)
	const draft = `{"name":"3П328А-2"}`
	status, body, _ = cl.do(ctx, http.MethodPost, rename, draft, nil)
	renamed := r.check("rest/rename", "Переименование сохраняет ID и определяет систему ГОСТ",
		status == http.StatusOK && json.Unmarshal([]byte(body), &dst) == nil && dst.Card.ID == src.Card.ID &&
			dst.Card.Version == src.Card.Version+1 && dst.Previous == "ЭП328А-2" && dst.Card.Designation == "3П328А-2" &&
			dst.Card.System == "gost", detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodPost, rename, draft, nil)
	r.check("rest/rename-retry", "Повтор переименования возвращает 409",
		status == http.StatusConflict && strings.Contains(body, "record_conflict"), detail(status, body)...)
	if renamed {
		cl.do(ctx, http.MethodDelete, "/components/transistor/"+url.PathEscape(dst.Card.Designation), "", nil)
	}

	// Реестр источников (CC-17): применение определений (идемпотентность),
	// страница с поиском и ETag, чтение по коду, удаление — связанный
	// источник 409 source_in_use, снятие ссылки чистит сироту (адресная
	// чистка секции), осиротевший заранее — 204.
	status, body, _ = cl.do(ctx, http.MethodPost, "/sources",
		`[{"code":"qa_ref","title":"Справочник QA","type":"handbook","year":1985},
		  {"code":"qa_orphan","title":"Запасной источник","type":"book"}]`, nil)
	r.check("rest/sources-apply", "POST /sources: применение определений — 200 applied",
		status == http.StatusOK && strings.Contains(body, `"applied":true`),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodPost, "/sources",
		`[{"code":"qa_ref","title":"Справочник QA","type":"handbook","year":1985}]`, nil)
	r.check("rest/sources-apply-idempotent", "POST /sources: повторное применение — applied:false",
		status == http.StatusOK && strings.Contains(body, `"applied":false`),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet, "/sources?q=qa", "", nil)
	r.check("rest/sources-list", "GET /sources: страница реестра с поиском",
		status == http.StatusOK && strings.Contains(body, `"code":"qa_ref"`) &&
			strings.Contains(body, `"total":2`),
		detail(status, body)...)
	_, _, hdr = cl.do(ctx, http.MethodGet, "/sources?q=qa", "", nil)
	status, _, _ = cl.do(ctx, http.MethodGet, "/sources?q=qa", "",
		map[string]string{"If-None-Match": hdr.Get("Etag")})
	r.check("rest/sources-etag", "GET /sources: ETag → 304",
		status == http.StatusNotModified, detail(status, "")...)
	status, body, _ = cl.do(ctx, http.MethodGet, "/sources/qa_ref", "", nil)
	r.check("rest/sources-get", "GET /sources/{code}: определение источника",
		status == http.StatusOK && strings.Contains(body, "Справочник QA") &&
			strings.Contains(body, `"type_name"`),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet, "/sources/nope", "", nil)
	r.check("rest/sources-get-404", "GET /sources/{code}: неизвестный код — 404",
		status == http.StatusNotFound, detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodDelete, "/sources/qa_orphan", "", nil)
	r.check("rest/sources-delete", "DELETE /sources/{code}: источник без ссылок — 204",
		status == http.StatusNoContent, detail(status, body)...)
	cl.do(ctx, http.MethodDelete, "/components/transistor/2N9014", "", nil) // остаток прошлого прогона
	status, _, _ = cl.do(ctx, http.MethodPost, "/components",
		`{"name":"2N9014","sources":["qa_ref"]}`, nil)
	if !r.check("rest/sources-device", "POST /components со ссылкой на источник — 201",
		status == http.StatusCreated, detail(status, "")...) {
		return
	}
	status, body, _ = cl.do(ctx, http.MethodDelete, "/sources/qa_ref", "", nil)
	r.check("rest/sources-delete-inuse", "DELETE /sources/{code}: связанный — 409 source_in_use",
		status == http.StatusConflict && strings.Contains(body, "source_in_use"),
		detail(status, body)...)
	status, _, _ = cl.do(ctx, http.MethodPut, "/components/transistor/2N9014",
		`{"name":"2N9014","sources":[]}`, nil)
	r.check("rest/sources-unlink", "PUT /components: снятие ссылки — 200",
		status == http.StatusOK, detail(status, "")...)
	status, body, _ = cl.do(ctx, http.MethodDelete, "/sources/qa_ref", "", nil)
	r.check("rest/sources-unlink-orphan", "снятие ссылки чистит сироту — повторный DELETE 404",
		status == http.StatusNotFound, detail(status, body)...)
	cl.do(ctx, http.MethodDelete, "/components/transistor/2N9014", "", nil)

	// Потоковый импорт NDJSON: синхронный отчёт после EOF,
	// повторный запрос — Skipped, синтаксис — 400 invalid_import_file,
	// посторонний параметр — 400. КТ361Б — не входит в data/.
	// Content-Type — заявленный спецификацией application/x-ndjson.
	ndjsonCT := map[string]string{"Content-Type": "application/x-ndjson"}
	ndjson := "{\"transistors\": {\"name\": \"КТ361Б\", \"attributes\": {\"structure\": \"pnp\"}}}\n"
	status, body, _ = cl.do(ctx, http.MethodPost, "/import", ndjson, ndjsonCT)
	r.check("rest/import", "POST /import: потоковый импорт NDJSON — синхронный отчёт",
		status == http.StatusOK && strings.Contains(body, `"records":1`) &&
			strings.Contains(body, `"issues":[]`) &&
			(strings.Contains(body, `"added":1`) || strings.Contains(body, `"skipped":1`)),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodPost, "/import", ndjson, ndjsonCT)
	r.check("rest/import-idempotent", "POST /import: повторный импорт — Skipped без записи",
		status == http.StatusOK && strings.Contains(body, `"skipped":1`),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodPost, "/import", "{\"transistors\":\n", ndjsonCT)
	r.check("rest/import-syntax", "POST /import: синтаксис строки — 400 invalid_import_file",
		status == http.StatusBadRequest && strings.Contains(body, "invalid_import_file"),
		detail(status, body)...)
	// dry_run: контрольный прогон нового тела без записи в БД.
	status, body, _ = cl.do(ctx, http.MethodPost, "/import?dry_run=true",
		"{\"transistors\": {\"name\": \"ГТ115Г\"}}\n", ndjsonCT)
	r.check("rest/import-dry-run", "POST /import?dry_run=true: контрольный прогон без записи",
		status == http.StatusOK && strings.Contains(body, `"dry_run":true`) &&
			strings.Contains(body, `"added":1`) &&
			(strings.Contains(body, `"catalog_applied":false`)),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet,
		"/components?kind=transistor&"+url.Values{"q": {"ГТ115"}}.Encode(), "", nil)
	r.check("rest/import-dry-run-no-write", "dry_run: записи в БД нет",
		status == http.StatusOK && !strings.Contains(body, "ГТ115Г"),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodPost, "/import?dry_run=1", "{}\n", ndjsonCT)
	r.check("rest/import-dry-run-invalid", "POST /import: dry_run не true/false — 400 validation_failed",
		status == http.StatusBadRequest && strings.Contains(body, "validation_failed"),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodPost, "/import?bogus=1", "{}\n", ndjsonCT)
	r.check("rest/import-unknown-param", "POST /import: посторонний параметр — 400 validation_failed",
		status == http.StatusBadRequest && strings.Contains(body, "validation_failed") &&
			strings.Contains(body, "unknown query parameter"),
		detail(status, body)...)

	// Документные форматы импорта: jsonc (комментарии) и yaml — документ
	// целиком по Content-Type; ГТ115Г не писалась (dry-run выше), КТ361Б
	// уже импортирована. Отсутствие заголовка — 400 (умолчания нет).
	jsonc := "// наполнение\n{\"transistors\": [{\"name\": \"ГТ115Г\", \"attributes\": {\"structure\": \"pnp\"}}]}\n"
	status, body, _ = cl.do(ctx, http.MethodPost, "/import", jsonc,
		map[string]string{"Content-Type": "application/json"})
	r.check("rest/import-jsonc", "POST /import: jsonc-документ (application/json) — синхронный отчёт",
		status == http.StatusOK && strings.Contains(body, `"records":1`) &&
			strings.Contains(body, `"added":1`) && strings.Contains(body, `"issues":[]`),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodPost, "/import",
		"transistors:\n  - name: КТ361Б\n",
		map[string]string{"Content-Type": "application/yaml"})
	r.check("rest/import-yaml", "POST /import: yaml-документ (application/yaml) — синхронный отчёт",
		status == http.StatusOK && strings.Contains(body, `"records":1`) &&
			strings.Contains(body, `"skipped":1`),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodPost, "/import", "", nil)
	r.check("rest/import-no-content-type", "POST /import без Content-Type — 400 validation_failed",
		status == http.StatusBadRequest && strings.Contains(body, "validation_failed") &&
			strings.Contains(body, "Content-Type"),
		detail(status, body)...)

	// suggest по префиксу и неизвестный маршрут.
	status, body, _ = cl.do(ctx, http.MethodGet,
		"/suggest?"+url.Values{"q": {"КТ3"}, "kind": {"transistor"}}.Encode(), "", nil)
	r.check("rest/suggest", "GET /suggest: автодополнение по префиксу",
		status == http.StatusOK && strings.Contains(body, "designation"),
		detail(status, body)...)
	status, body, _ = cl.do(ctx, http.MethodGet, "/bogus", "", nil)
	r.check("rest/route-404", "неизвестный маршрут — 404",
		status == http.StatusNotFound, detail(status, body)...)
}

// jsonCT — Content-Type JSON-тел запросов.
const jsonCT = "application/json"

// restClient — HTTP-клиент ноги REST.
type restClient struct {
	base   string
	client *http.Client
}

// do выполняет запрос к пути path (с запросом) и возвращает статус, тело
// и заголовки ответа.
func (c restClient) do(ctx context.Context, method, path, body string, headers map[string]string) (int, string, http.Header) {
	reqCtx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, c.base+path, reader)
	if err != nil {
		return 0, "запрос: " + err.Error(), nil
	}
	if body != "" {
		req.Header.Set("Content-Type", jsonCT)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, "запрос: " + err.Error(), nil
	}
	defer resp.Body.Close() //nolint:errcheck — тело читается целиком
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, "чтение тела: " + err.Error(), resp.Header
	}
	return resp.StatusCode, string(data), resp.Header
}

// searchFirstID — стабильный id первой записи поиска транзисторов.
func searchFirstID(ctx context.Context, c restClient) string {
	status, body, _ := c.do(ctx, http.MethodGet, "/components?kind=transistor&limit=1", "", nil)
	if status != http.StatusOK {
		return ""
	}
	var page struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &page); err != nil || len(page.Items) == 0 {
		return ""
	}
	return fmt.Sprintf("%d", page.Items[0].ID)
}

// detail — детали HTTP-проверки: статус и фрагмент тела; обрезка — по границе
// рун (обозначения в телах кириллические, байтовая обрезка порвала бы символ).
func detail(status int, body string) []string {
	d := fmt.Sprintf("status=%d", status)
	if rs := []rune(body); len(rs) > 300 {
		body = string(rs[:300]) + "…"
	}
	if body = strings.TrimSpace(body); body != "" {
		d += ", body: " + body
	}
	return []string{d}
}

// tailFile — последние n непустых строк файла (лог restsrv при отказе).
func tailFile(path string, n int) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	lines := trimSpaceLines(string(data))
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}
