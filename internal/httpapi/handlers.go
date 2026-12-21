package httpapi

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/internal/importer"
	"github.com/billydos/components-catalog/internal/service"
)

// Хендлеры /api/v1 — тонкие транспорты над сервисным слоем: разбор
// запроса, вызов сервиса, вывод (docs/plan/04-module-functionality.md §2).

// handleKinds — GET /api/v1/kinds: классы приборов.
func (a *API) handleKinds(w *responseWriter, r *http.Request, _ map[string]string) {
	snap, err := a.app.Snapshot(r.Context())
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	nm := newNames(snap, requestLang(r))
	resp := kindsResponseJSON{Kinds: make([]kindDefJSON, 0, len(snap.Kinds))}
	for _, k := range snap.Kinds {
		resp.Kinds = append(resp.Kinds, kindDefJSON{
			Code: string(k.Code), Name: nm.KindName(string(k.Code)),
		})
	}
	varyLanguage(w)
	writeJSON(w, http.StatusOK, resp)
}

// handleCatalog — GET /api/v1/catalog: снимок каталога для построения
// форм и фильтров; ETag по catalog_revision и локали представления
// (сайт кэширует до смены; Vary: Accept-Language — RFC 9110).
func (a *API) handleCatalog(w *responseWriter, r *http.Request, _ map[string]string) {
	snap, err := a.app.Snapshot(r.Context())
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	lang := requestLang(r)
	varyLanguage(w)
	etag := catalogETag(snap.Revision, lang)
	w.Header().Set("ETag", etag)
	if etagMatch(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, catalogToJSON(newNames(snap, lang), snap))
}

// handleStats — GET /api/v1/stats: количества по классам, версия схемы,
// ревизии; с kind — фасетные агрегаты значений параметров класса:
// min/max численных параметров и частоты текстовых/enum значений.
// Повтор разбираемого параметра и посторонний ключ запроса — 400.
func (a *API) handleStats(w *responseWriter, r *http.Request, _ map[string]string) {
	values, err := parseStrictQuery(r)
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	if err := rejectDuplicateParams(values, "kind"); err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if name != "kind" {
			a.writeError(w, r, http.StatusBadRequest, domain.CodeValidationFailed,
				domain.MsgApiQueryParamUnknown, name)
			return
		}
	}
	if kind := values.Get("kind"); kind != "" {
		lang := requestLang(r)
		a.serveVersioned(w, r, func(view *service.ReadView) (string, any, error) {
			if _, ok := view.Snapshot.Kind(domain.Kind(kind)); !ok {
				return "", nil, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgKindUnknown, kind)
			}
			tag := statsETag(view.Snapshot.Revision, view.DataRevision, kind, lang)
			if etagMatch(r, tag) {
				return tag, nil, nil
			}
			ps, err := view.ParameterStats(r.Context(), domain.Kind(kind))
			if err != nil {
				return "", nil, err
			}
			return tag, parameterStatsToJSON(newNames(view.Snapshot, lang), ps), nil
		})
		return
	}
	st, err := a.app.Stats(r.Context())
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	kinds := make(map[string]int, len(st.Counts))
	for k, n := range st.Counts {
		kinds[string(k)] = n
	}
	writeJSON(w, http.StatusOK, statsJSON{
		SchemaVersion:   st.SchemaVersion,
		CatalogRevision: st.CatalogRevision,
		DataRevision:    st.DataRevision,
		Total:           st.Total,
		Kinds:           kinds,
	})
}

// parseStrictQuery разбирает строку запроса строго: url.Values.Query()
// молча отбрасывает всю строку при ошибке разбора («?kind=transistor;q=x»
// даёт пустые фильтры и 200 без фильтрования) — здесь ошибка разбора
// становится 400 (строгий контракт параметров запроса).
func parseStrictQuery(r *http.Request) (url.Values, error) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, domain.NewErrorf(domain.CodeValidationFailed,
			domain.MsgApiQueryInvalid, err.Error())
	}
	return values, nil
}

// handleSearch — GET /api/v1/components: подстрока обозначения, система,
// фильтры полей/атрибутов/параметров, сортировка, пагинация; ETag —
// ревизии каталога и данных, хэш канонической строки запроса и локаль
// представления (разные фильтры или локали — разные ETag; Vary:
// Accept-Language).
// Разбор параметров и сервисная валидация запроса — строго
// до проверки ETag: ошибки 400 (транспортные и семантические) приоритетнее
// отсечения 304, в том числе для If-None-Match: *.
func (a *API) handleSearch(w *responseWriter, r *http.Request, _ map[string]string) {
	values, err := parseStrictQuery(r)
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	lang := requestLang(r)
	a.serveVersioned(w, r, func(view *service.ReadView) (string, any, error) {
		q, err := parseSearchQuery(values, view.Snapshot)
		if err != nil {
			return "", nil, err
		}
		if err := view.ValidateSearch(q); err != nil {
			return "", nil, err
		}
		tag := searchETag(view.Snapshot.Revision, view.DataRevision, values, lang)
		if etagMatch(r, tag) {
			return tag, nil, nil
		}
		page, err := view.Search(r.Context(), q)
		if err != nil {
			return "", nil, err
		}
		return tag, searchPageToJSON(newNames(view.Snapshot, lang), q.Values, page), nil
	})
}

// serveVersioned читает ревизии и тело ответа по одному снимку. После
// валидации запроса read может вернуть только ETag для ответа 304.
func (a *API) serveVersioned(w *responseWriter, r *http.Request, read func(*service.ReadView) (string, any, error)) {
	tag, body, err := func() (string, any, error) {
		view, err := a.app.ReadView(r.Context())
		if err != nil {
			return "", nil, err
		}
		defer view.Close() // освобождаем соединение до отправки ответа клиенту
		return read(view)
	}()
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	varyLanguage(w)
	w.Header().Set("ETag", tag)
	if body == nil {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// handleGet — GET /api/v1/components/{kind}/{designation}: карточка
// (поля, атрибуты, группы значений, исполнения, аналоги, производители).
func (a *API) handleGet(w *responseWriter, r *http.Request, params map[string]string) {
	kind := domain.Kind(params["kind"])
	snap, err := checkKind(r, a.app, kind)
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	card, found, err := a.app.Services().Devices.Get(r.Context(), kind, params["designation"])
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	if !found {
		a.writeError(w, r, http.StatusNotFound, domain.CodeNotFound,
			domain.MsgApiCardNotFound, params["designation"])
		return
	}
	varyLanguage(w)
	writeJSON(w, http.StatusOK, cardToJSON(newNames(snap, requestLang(r)), card))
}

// handleGetByID — GET /api/v1/components/id/{id}: карточка по стабильному
// id (обозначения с «/» адресуются этим путём или поиском).
func (a *API) handleGetByID(w *responseWriter, r *http.Request, params map[string]string) {
	id, err := strconv.ParseInt(params["id"], 10, 64)
	if err != nil {
		a.writeError(w, r, http.StatusBadRequest, domain.CodeValidationFailed, domain.MsgApiBadID)
		return
	}
	snap, err := a.app.Snapshot(r.Context())
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	card, found, err := a.app.Services().Devices.GetByID(r.Context(), id)
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	if !found {
		a.writeError(w, r, http.StatusNotFound, domain.CodeNotFound,
			domain.MsgApiIdNotFound, params["id"])
		return
	}
	varyLanguage(w)
	writeJSON(w, http.StatusOK, cardToJSON(newNames(snap, requestLang(r)), card))
}

// handleSuggest — GET /api/v1/suggest: автодополнение по префиксу
// обозначения (хендлер отключается конфигурацией — не монтируется).
// Повтор разбираемого параметра и посторонний ключ запроса — 400.
func (a *API) handleSuggest(w *responseWriter, r *http.Request, _ map[string]string) {
	values, err := parseStrictQuery(r)
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	if err := rejectDuplicateParams(values, "q", "kind", "limit"); err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if name != "q" && name != "kind" && name != "limit" {
			a.writeError(w, r, http.StatusBadRequest, domain.CodeValidationFailed,
				domain.MsgApiQueryParamUnknown, name)
			return
		}
	}
	q := values.Get("q")
	if q == "" {
		a.writeError(w, r, http.StatusBadRequest, domain.CodeValidationFailed, domain.MsgApiQMissing)
		return
	}
	kind := domain.Kind(values.Get("kind"))
	limit, exists, err := queryLimit(values["limit"], service.SuggestLimitMax)
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	if !exists {
		limit = service.SuggestDefaultLimit
	}
	suggests, err := a.app.Services().Designations.Suggest(r.Context(), q, kind, limit)
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	resp := suggestResponseJSON{Items: make([]suggestionJSON, 0, len(suggests))}
	for _, s := range suggests {
		resp.Items = append(resp.Items, suggestionJSON{
			Kind: string(s.Kind), System: string(s.System), Designation: s.Designation,
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleParse — GET /api/v1/parse: разбор обозначения (автодетект либо
// явная система/класс) с перечнем кандидатов строгих систем — основа UX
// ввода обозначения; разбор — только сервисный слой. Повтор разбираемого
// параметра и посторонний ключ запроса — 400.
func (a *API) handleParse(w *responseWriter, r *http.Request, _ map[string]string) {
	values, err := parseStrictQuery(r)
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	if err := rejectDuplicateParams(values, "designation", "system", "kind"); err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if name != "designation" && name != "system" && name != "kind" {
			a.writeError(w, r, http.StatusBadRequest, domain.CodeValidationFailed,
				domain.MsgApiQueryParamUnknown, name)
			return
		}
	}
	designation := values.Get("designation")
	if designation == "" {
		a.writeError(w, r, http.StatusBadRequest, domain.CodeValidationFailed, domain.MsgApiDesignationMissing)
		return
	}
	p, candidates, err := a.app.Services().Designations.ParseWithCandidates(
		r.Context(), designation,
		domain.System(values.Get("system")), domain.Kind(values.Get("kind")))
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	writeJSON(w, http.StatusOK, parseToJSON(p, candidates))
}

// handleChanges — GET /api/v1/changes: поток событий изменений записей
// (change feed) для инкрементальной синхронизации
// производных индексов сайта; курсор — id последнего полученного события
// (after). Фид покрывает только изменения данных (data_revision):
// изменения каталога отслеживаются ETag GET /catalog. Повтор разбираемого
// параметра и посторонний ключ запроса — 400 (опечатки курсора не молчат).
func (a *API) handleChanges(w *responseWriter, r *http.Request, _ map[string]string) {
	values, err := parseStrictQuery(r)
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	if err := rejectDuplicateParams(values, "after", "limit"); err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if name != "after" && name != "limit" {
			a.writeError(w, r, http.StatusBadRequest, domain.CodeValidationFailed,
				domain.MsgApiQueryParamUnknown, name)
			return
		}
	}
	after := int64(0)
	if vs := values["after"]; len(vs) > 0 {
		n, perr := strconv.ParseInt(vs[0], 10, 64)
		if perr != nil || n < 0 {
			a.writeError(w, r, http.StatusBadRequest, domain.CodeValidationFailed,
				domain.MsgApiAfterNonNeg)
			return
		}
		after = n
	}
	limit, exists, err := queryLimit(values["limit"], service.ChangesLimitMax)
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	if !exists {
		limit = service.ChangesDefaultLimit
	}
	page, err := a.app.Services().Devices.Changes(r.Context(), after, limit)
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	writeJSON(w, http.StatusOK, changesToJSON(page))
}

// handleImport — POST /api/v1/import: импорт файла наполнения. Формат
// тела — обязательный заголовок Content-Type (application/x-ndjson,
// application/json — jsonc, application/yaml): NDJSON читается построчно
// без загрузки целиком и без потолка тела запроса — память ограничена
// потолком строки сканера (16 МиБ); документные форматы читаются целиком
// с потолком тела maxImportBodyBytes. Ответ — синхронный отчёт после EOF
// (Issues-модель: корректные записи применяются, ошибочные — нет, отчёт —
// 200 даже с проблемами). Параметр dry_run=true|false — контрольный прогон
// без записи в БД (тот же конвейер проверок, отчёт помечен dry_run; как и в
// Go API и CLI). force=true разрешает смену подразумеваемых условий
// и единиц. Неизвестный или повторный ключ вызывает ошибку 400.
// Жёсткая ошибка — только синтаксис формата и чтения
// потока (400 invalid_import_file). Прогресс по REST не отдаётся —
// запрос синхронный (наблюдение — хук метрик); запись монтируется
// сайтом только в защищённые маршруты.
func (a *API) handleImport(w *responseWriter, r *http.Request, _ map[string]string) {
	values, err := parseStrictQuery(r)
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	if err := rejectDuplicateParams(values, "dry_run", "force"); err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	// Посторонние ключи отсекаются до разбора значений (как handleStats/
	// handleChanges): комбинированный опечаточный запрос получает
	// детерминированную ошибку постороннего ключа.
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if name != "dry_run" && name != "force" {
			a.writeError(w, r, http.StatusBadRequest, domain.CodeValidationFailed,
				domain.MsgApiQueryParamUnknown, name)
			return
		}
	}
	for _, name := range []string{"dry_run", "force"} {
		if vs := values[name]; len(vs) > 0 && vs[0] != "true" && vs[0] != "false" {
			a.writeError(w, r, http.StatusBadRequest, domain.CodeValidationFailed,
				domain.MsgApiBoolParam, name)
			return
		}
	}
	dryRun := values.Get("dry_run") == "true"
	var opts []importer.ImportOption
	if values.Get("force") == "true" {
		opts = append(opts, importer.WithForce())
	}
	format, err := importContentType(r.Header.Get("Content-Type"))
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	// Документные форматы разбираются из памяти: тело читается здесь
	// (потолок — maxImportBodyBytes), чтобы ошибки чтения и потолка
	// остались транспортными (400), а не инфраструктурными (500) на пути
	// из импортёра. NDJSON уходит в импортёр потоком — без потолка тела.
	var body io.Reader = r.Body
	if format != importer.FormatNDJSON {
		data, rerr := io.ReadAll(http.MaxBytesReader(w.ResponseWriter, r.Body, maxImportBodyBytes))
		if rerr != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(rerr, &tooLarge) {
				a.writeError(w, r, http.StatusBadRequest, domain.CodeInvalidImportFile,
					domain.MsgApiImportBodyTooLarge, maxImportBodyBytes>>20)
				return
			}
			a.writeError(w, r, http.StatusBadRequest, domain.CodeInvalidImportFile,
				domain.MsgApiBodyRead)
			return
		}
		body = bytes.NewReader(data)
	}
	rep, err := importer.New(a.app).ImportFormat(r.Context(), body, format, dryRun, opts...)
	if err != nil {
		a.writeDomainErr(w, r, err, false)
		return
	}
	// Инфраструктурные проблемы прогона (не-доменные ошибки применения)
	// наружу отдаются санитизированным фиксированным текстом
	// (importReportToJSON); технические детали — только здесь.
	for _, iss := range rep.Issues {
		if iss.MsgID == domain.MsgInternalError {
			a.log.Error("импорт: непредвиденная проблема записи",
				"record", iss.Record, "line", iss.Line, "error", iss.Message)
		}
	}
	writeJSON(w, http.StatusOK, importReportToJSON(requestLang(r), &rep))
}

// importContentType — формат тела POST /import по заголовку Content-Type
// (план 04 §2): заголовок обязателен, умолчания нет; параметры медиатипа
// (charset) допускаются и игнорируются. Отсутствующий и неподдерживаемый
// тип — 400 validation_failed.
func importContentType(header string) (importer.Format, error) {
	if strings.TrimSpace(header) == "" {
		return "", domain.NewErrorf(domain.CodeValidationFailed, domain.MsgApiImportCTMissing)
	}
	mediaType, _, err := mime.ParseMediaType(header)
	if err != nil {
		return "", domain.NewErrorf(domain.CodeValidationFailed,
			domain.MsgApiImportCTUnknown, strings.TrimSpace(header))
	}
	switch mediaType {
	case "application/x-ndjson":
		return importer.FormatNDJSON, nil
	case "application/json":
		return importer.FormatJSONC, nil
	case "application/yaml":
		return importer.FormatYAML, nil
	}
	return "", domain.NewErrorf(domain.CodeValidationFailed,
		domain.MsgApiImportCTUnknown, mediaType)
}

// handleCreate — POST /api/v1/components: создание; тело — запись
// наполнения (name/system + секции), класс — автодетект по обозначению
// (для system other создание адресуется PUT с классом в пути).
// Существующий (kind, designation) — 409 already_exists без изменения
// записи: сервисный Create атомарно отказывает (гонка параллельных POST
// не применяет секций проигравшего к чужой записи).
func (a *API) handleCreate(w *responseWriter, r *http.Request, _ map[string]string) {
	in, err := a.readRecordBody(w, r)
	if err != nil {
		a.writeDomainErr(w, r, err, false)
		return
	}
	p, err := a.app.Services().Designations.ParseForSystem(r.Context(), in.Name, in.System, in.Kind)
	if err != nil {
		a.writeDomainErr(w, r, err, false)
		return
	}
	outcome, err := a.app.Services().Devices.Create(r.Context(), in)
	if err != nil {
		a.writeDomainErr(w, r, err, false)
		return
	}
	card, found, err := a.app.Services().Devices.Get(r.Context(), p.Kind, p.Designation)
	if err != nil {
		a.writeErr(w, r, err)
		return
	}
	if !found {
		a.writeError(w, r, http.StatusNotFound, domain.CodeNotFound,
			domain.MsgApiCardNotFound, p.Designation)
		return
	}
	snap, err := a.app.Snapshot(r.Context())
	if err != nil {
		a.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, upsertResponseJSON{
		Outcome: string(outcome), Card: cardToJSON(newNames(snap, requestLang(r)), card),
	})
}

// handlePut — PUT /api/v1/components/{kind}/{designation}: upsert
// с семантикой секций; name тела обязан совпадать с designation пути
// (422 designation_mismatch).
func (a *API) handlePut(w *responseWriter, r *http.Request, params map[string]string) {
	kind := domain.Kind(params["kind"])
	if _, err := checkKind(r, a.app, kind); err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	in, err := a.readRecordBody(w, r)
	if err != nil {
		a.writeDomainErr(w, r, err, false)
		return
	}
	pathDesignation, err := domain.Canonicalize(params["designation"])
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	bodyDesignation, err := domain.Canonicalize(in.Name)
	if err != nil {
		a.writeDomainErr(w, r, err, false)
		return
	}
	if bodyDesignation != pathDesignation {
		a.writeError(w, r, http.StatusUnprocessableEntity, domain.CodeDesignationMismatch, domain.MsgApiDesignationMismatch)
		return
	}
	// Разбор может дополнить обозначение после канонизации, как в JIS.
	parsed, err := a.app.Services().Designations.ParseForSystem(r.Context(), in.Name, in.System, kind)
	if err != nil {
		a.writeDomainErr(w, r, err, false)
		return
	}
	if parsed.Designation != pathDesignation {
		a.writeError(w, r, http.StatusUnprocessableEntity, domain.CodeDesignationMismatch, domain.MsgApiDesignationMismatch)
		return
	}
	in.Kind = kind
	outcome, err := a.app.Services().Devices.Upsert(r.Context(), in)
	if err != nil {
		a.writeDomainErr(w, r, err, false)
		return
	}
	card, found, err := a.app.Services().Devices.Get(r.Context(), kind, pathDesignation)
	if err != nil {
		a.writeErr(w, r, err)
		return
	}
	if !found {
		// Запись удалена между применением и чтением карточки — 404,
		// как соседние пути (не внутренняя ошибка с nil-текстом).
		a.writeError(w, r, http.StatusNotFound, domain.CodeNotFound,
			domain.MsgApiCardNotFound, pathDesignation)
		return
	}
	snap, err := a.app.Snapshot(r.Context())
	if err != nil {
		a.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, upsertResponseJSON{
		Outcome: string(outcome), Card: cardToJSON(newNames(snap, requestLang(r)), card),
	})
}

// handleRename принимает исходный адрес и версию отдельно от тела PUT.
// Обозначение в строке запроса может содержать косую черту.
func (api *API) handleRename(w *responseWriter, r *http.Request, params map[string]string) {
	values, err := parseStrictQuery(r)
	if err != nil {
		api.writeDomainErr(w, r, err, true)
		return
	}
	if err := rejectDuplicateParams(values, "kind", "designation", "version"); err != nil {
		api.writeDomainErr(w, r, err, true)
		return
	}
	for _, key := range slices.Sorted(maps.Keys(values)) {
		if key != "kind" && key != "designation" && key != "version" {
			api.writeError(w, r, http.StatusBadRequest, domain.CodeValidationFailed, domain.MsgApiQueryParamUnknown, key)
			return
		}
	}
	id, idErr := strconv.ParseInt(params["id"], 10, 64)
	version, versionErr := strconv.ParseInt(values.Get("version"), 10, 64)
	if idErr != nil || versionErr != nil || id <= 0 || version <= 0 {
		api.writeError(w, r, http.StatusBadRequest, domain.CodeValidationFailed, domain.MsgSvcRenameVersion)
		return
	}
	kind := domain.Kind(values.Get("kind"))
	if _, err := checkKind(r, api.app, kind); err != nil {
		api.writeDomainErr(w, r, err, true)
		return
	}
	old, err := domain.Canonicalize(values.Get("designation"))
	if err != nil {
		api.writeDomainErr(w, r, err, true)
		return
	}
	in, err := api.readRecordBody(w, r)
	if err != nil {
		api.writeDomainErr(w, r, err, false)
		return
	}
	in.Kind = kind
	src := service.RenameSource{ID: id, Designation: old, Version: version}
	card, snap, err := api.app.Services().Devices.RenameWithSnapshot(r.Context(), src, in)
	if err != nil {
		api.writeDomainErr(w, r, err, false)
		return
	}
	writeJSON(w, http.StatusOK, renameResponseJSON{
		PreviousDesignation: old, Card: cardToJSON(newNames(snap, requestLang(r)), card),
	})
}

// handleDelete — DELETE /api/v1/components/{kind}/{designation}:
// удаление (каскад из devices по дочерним таблицам, чистка сирот).
func (a *API) handleDelete(w *responseWriter, r *http.Request, params map[string]string) {
	kind := domain.Kind(params["kind"])
	if _, err := checkKind(r, a.app, kind); err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	deleted, err := a.app.Services().Devices.Delete(r.Context(), kind, params["designation"])
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	if !deleted {
		a.writeError(w, r, http.StatusNotFound, domain.CodeNotFound,
			domain.MsgApiCardNotFound, params["designation"])
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// readRecordBody читает и разбирает тело записи наполнения
// (общий читатель формата: дубликаты ключей — ошибка разбора).
// MaxBytesReader получает исходный ResponseWriter (не обёртку): сигнал
// requestTooLarge — закрытие соединения сервером — срабатывает только
// на оригинальном writer'е net/http.
func (a *API) readRecordBody(w *responseWriter, r *http.Request) (service.DeviceInput, error) {
	data, err := io.ReadAll(http.MaxBytesReader(w.ResponseWriter, r.Body, maxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return service.DeviceInput{}, domain.NewErrorf(domain.CodeInvalidImportFile, domain.MsgApiBodyTooLarge)
		}
		return service.DeviceInput{}, domain.NewErrorf(domain.CodeInvalidImportFile, domain.MsgApiBodyRead)
	}
	snap, err := a.app.Snapshot(r.Context())
	if err != nil {
		return service.DeviceInput{}, err
	}
	return importer.ReadRecordJSON(data, snap)
}

// handleSourcesList — GET /api/v1/sources: страница реестра источников
// в порядке кода (CC-17): q — подстрока по коду/названию
// (регистронезависимо; кириллица — postgres), limit/offset — пагинация.
// ETag — по ревизиям каталога и данных, канонической строке запроса и
// локали представления (searchETag): изменение реестра или названий
// каталога двигает ревизию, повторные заходы отсекаются 304. Повтор
// разбираемого параметра и посторонний ключ запроса — 400.
func (a *API) handleSourcesList(w *responseWriter, r *http.Request, _ map[string]string) {
	values, err := parseStrictQuery(r)
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	if err := rejectDuplicateParams(values, "q", "limit", "offset"); err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if name != "q" && name != "limit" && name != "offset" {
			a.writeError(w, r, http.StatusBadRequest, domain.CodeValidationFailed,
				domain.MsgApiQueryParamUnknown, name)
			return
		}
	}
	q := service.SourcesQuery{Q: values.Get("q")}
	limit, exists, err := queryLimit(values["limit"], service.SourcesLimitMax)
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	if !exists {
		limit = service.SourcesDefaultLimit
	}
	q.Limit = limit
	if vs := values["offset"]; len(vs) > 0 {
		n, perr := strconv.Atoi(vs[0])
		if perr != nil || n < 0 {
			a.writeError(w, r, http.StatusBadRequest, domain.CodeValidationFailed,
				domain.MsgApiOffsetNonNeg)
			return
		}
		q.Offset = n
	}
	lang := requestLang(r)
	a.serveVersioned(w, r, func(view *service.ReadView) (string, any, error) {
		tag := searchETag(view.Snapshot.Revision, view.DataRevision, values, lang)
		if etagMatch(r, tag) {
			return tag, nil, nil
		}
		page, err := view.SourcePage(r.Context(), q)
		if err != nil {
			return "", nil, err
		}
		return tag, sourcesPageToJSON(newNames(view.Snapshot, lang), page), nil
	})
}

// handleSourceGet — GET /api/v1/sources/{code}: определение источника
// с локализуемым type_name; 404 — кода нет в реестре.
func (a *API) handleSourceGet(w *responseWriter, r *http.Request, params map[string]string) {
	def, err := a.app.Services().Sources.GetByCode(r.Context(), params["code"])
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	if def == nil {
		a.writeError(w, r, http.StatusNotFound, domain.CodeNotFound,
			domain.MsgApiSourceNotFound, params["code"])
		return
	}
	snap, err := a.app.Snapshot(r.Context())
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	varyLanguage(w)
	writeJSON(w, http.StatusOK, sourceToJSON(newNames(snap, requestLang(r)), *def))
}

// handleSourcesApply — POST /api/v1/sources: применение определений
// (тело — массив в форме корневой секции sources файла импорта, общим
// читателем формата) существующим Apply: upsert по коду, валидация,
// идемпотентность. Ответ {applied} — фактическое изменение реестра
// (повторное применение без изменений — false, ревизию не двигает).
func (a *API) handleSourcesApply(w *responseWriter, r *http.Request, _ map[string]string) {
	data, err := io.ReadAll(http.MaxBytesReader(w.ResponseWriter, r.Body, maxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			a.writeError(w, r, http.StatusBadRequest, domain.CodeInvalidImportFile, domain.MsgApiBodyTooLarge)
			return
		}
		a.writeError(w, r, http.StatusBadRequest, domain.CodeInvalidImportFile, domain.MsgApiBodyRead)
		return
	}
	defs, err := importer.ReadSourcesJSON(data)
	if err != nil {
		a.writeDomainErr(w, r, err, false)
		return
	}
	snap, err := a.app.Snapshot(r.Context())
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	applied, err := a.app.Services().Sources.Apply(r.Context(), defs, snap)
	if err != nil {
		a.writeDomainErr(w, r, err, false)
		return
	}
	writeJSON(w, http.StatusOK, sourcesApplyJSON{Applied: applied})
}

// handleSourceDelete — DELETE /api/v1/sources/{code}: удаление
// источника без ссылок записей; связанный — 409 source_in_use
// (ссылки записей — данные записей, каскада нет), неизвестный код —
// 404.
func (a *API) handleSourceDelete(w *responseWriter, r *http.Request, params map[string]string) {
	deleted, err := a.app.Services().Sources.Delete(r.Context(), params["code"])
	if err != nil {
		a.writeDomainErr(w, r, err, true)
		return
	}
	if !deleted {
		a.writeError(w, r, http.StatusNotFound, domain.CodeNotFound,
			domain.MsgApiSourceNotFound, params["code"])
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// requestLang — локаль отображаемых строк ответа: Accept-Language
// (q-значения, базовый подтег), по умолчанию en (D9).
func requestLang(r *http.Request) i18n.Language {
	return i18n.Negotiate(r.Header.Get("Accept-Language"))
}

// varyLanguage — метка кэшей: представление ответа выбирается по
// заголовку Accept-Language (локализованные строки — D9). Ставится на
// локализуемых ответах до записи заголовка — и на 200, и на 304:
// кэш, не различающий локали, отдаст представление чужого языка
// (RFC 9110/9111). Vary — списковое поле: уже поставленные сайтом
// значения (Accept-Encoding) дополняются, а не затираются.
func varyLanguage(w *responseWriter) {
	if !slices.Contains(w.Header().Values("Vary"), "Accept-Language") {
		w.Header().Add("Vary", "Accept-Language")
	}
}

// checkKind — класс пути существует в каталоге (текст ошибки — общий
// с сервисным слоем контракт); возвращает снимок каталога: хендлерам,
// которым снимок нужен для разрешителя отображаемых строк, не читают его
// повторно.
func checkKind(r *http.Request, app *service.App, kind domain.Kind) (*catalog.Snapshot, error) {
	snap, err := app.Snapshot(r.Context())
	if err != nil {
		return nil, err
	}
	if _, ok := snap.Kind(kind); !ok {
		return nil, domain.NewErrorf(domain.CodeValidationFailed,
			domain.MsgKindUnknown, string(kind))
	}
	return snap, nil
}
