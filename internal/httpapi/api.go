package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/internal/service"
)

// Config — конфигурация REST API (docs/plan/01-architecture.md §3: без глобальных
// переменных; конфигурацию передаёт сайт). DisableSuggest отключает
// GET /api/v1/suggest — хендлер не монтируется (docs/plan/04-module-
// functionality.md §2); Metrics — хук метрик сайта.
type Config struct {
	Log            *slog.Logger
	DisableSuggest bool
	Metrics        Metrics
}

// Metrics — хук метрик REST (docs/plan/04-module-functionality.md §5): счётчики
// и длительности вызовов по операциям; реализация — на стороне сайта,
// модуль свой экспорт метрик не заводит. errCode — код ошибки домена
// ("" — успешный запрос).
type Metrics interface {
	Observe(op string, status int, errCode string, duration time.Duration)
}

// API — версионируемый REST API /api/v1: тонкий транспорт над сервисным
// слоем приложения (без бизнес-логики), монтируемый в роутер сайта.
// Безопасен для одновременного использования несколькими горутинами.
type API struct {
	app     *service.App
	log     *slog.Logger
	metrics Metrics
	routes  []route
}

// New создаёт API над приложением. Приложение остаётся открытым на стороне
// сайта (App.Close — обязанность владельца). Набор маршрутов строится
// один раз (suggest отключается конфигурацией — исключается из набора).
func New(app *service.App, cfg Config) *API {
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	rts := routes
	if cfg.DisableSuggest {
		rts = make([]route, 0, len(routes))
		for _, rt := range routes {
			if rt.op == "suggest" {
				continue
			}
			rts = append(rts, rt)
		}
	}
	return &API{app: app, log: log, metrics: cfg.Metrics, routes: rts}
}

// Handler возвращает http.Handler REST /api/v1 для монтирования в роутер
// сайта (http.ServeMux: mux.Handle("/api/v1/", api.Handler())).
func (a *API) Handler() http.Handler { return a }

// apiPrefix — версионируемый префикс всех маршрутов.
const apiPrefix = "/api/v1"

// maxBodyBytes — потолок тела записи (POST/PUT компонентов): запись
// наполнения заведомо меньше; превышение — 400, а не неограниченное
// чтение. Потоковый POST /import с application/x-ndjson читается
// построчно без потолка, память ограничена потолком строки сканера
// (16 МиБ, internal/importer/ndjson.go); документные форматы импорта
// (jsonc/yaml) читаются целиком — им maxImportBodyBytes.
const maxBodyBytes = 8 << 20

// maxImportBodyBytes — потолок документного тела POST /import
// (application/json и application/yaml): документ разбирается целиком,
// потолок ограничивает память запроса; превышение — 400 (не 413 — та же
// модель ошибок, что у потолка строки NDJSON). Большие объёмы —
// NDJSON без потолка. Число симметрично потолку строки сканера.
const maxImportBodyBytes = 16 << 20

// route — маршрут: метод, шаблон пути (литеральные сегменты и «{параметр}»),
// предразобранные сегменты шаблона и operationId спецификации (совпадение
// закреплено тестом).
type route struct {
	method  string
	pattern string
	segs    []string
	op      string
	handler func(a *API, w *responseWriter, r *http.Request, params map[string]string)
}

// routes — таблица маршрутов /api/v1 (docs/plan/04-module-functionality.md §2);
// порядок значим: литеральный сегмент «id» точнее параметра {kind}.
var routes = []route{
	{method: http.MethodGet, pattern: apiPrefix + "/kinds", op: "kinds", handler: (*API).handleKinds},
	{method: http.MethodGet, pattern: apiPrefix + "/catalog", op: "catalog", handler: (*API).handleCatalog},
	{method: http.MethodGet, pattern: apiPrefix + "/stats", op: "stats", handler: (*API).handleStats},
	{method: http.MethodGet, pattern: apiPrefix + "/changes", op: "changes", handler: (*API).handleChanges},
	{method: http.MethodGet, pattern: apiPrefix + "/components", op: "components_list", handler: (*API).handleSearch},
	{method: http.MethodPost, pattern: apiPrefix + "/components", op: "components_create", handler: (*API).handleCreate},
	{method: http.MethodGet, pattern: apiPrefix + "/components/id/{id}", op: "components_by_id", handler: (*API).handleGetByID},
	{method: http.MethodPost, pattern: apiPrefix + "/components/id/{id}/rename", op: "components_rename", handler: (*API).handleRename},
	{method: http.MethodGet, pattern: apiPrefix + "/components/{kind}/{designation}", op: "components_get", handler: (*API).handleGet},
	{method: http.MethodPut, pattern: apiPrefix + "/components/{kind}/{designation}", op: "components_put", handler: (*API).handlePut},
	{method: http.MethodDelete, pattern: apiPrefix + "/components/{kind}/{designation}", op: "components_delete", handler: (*API).handleDelete},
	{method: http.MethodGet, pattern: apiPrefix + "/sources", op: "sources_list", handler: (*API).handleSourcesList},
	{method: http.MethodPost, pattern: apiPrefix + "/sources", op: "sources_apply", handler: (*API).handleSourcesApply},
	{method: http.MethodGet, pattern: apiPrefix + "/sources/{code}", op: "sources_get", handler: (*API).handleSourceGet},
	{method: http.MethodDelete, pattern: apiPrefix + "/sources/{code}", op: "sources_delete", handler: (*API).handleSourceDelete},
	{method: http.MethodGet, pattern: apiPrefix + "/suggest", op: "suggest", handler: (*API).handleSuggest},
	{method: http.MethodGet, pattern: apiPrefix + "/parse", op: "parse", handler: (*API).handleParse},
	{method: http.MethodPost, pattern: apiPrefix + "/import", op: "import", handler: (*API).handleImport},
}

func init() {
	for i := range routes {
		routes[i].segs = splitPath(routes[i].pattern)
	}
}

// activeRoutes — маршруты с учётом конфигурации (набор построен один
// раз при создании API: suggest отключаемый).
func (a *API) activeRoutes() []route {
	return a.routes
}

// opContextKey — ключ slog-контекста запроса (операция маршрута).
type opContextKey struct{}

// contextWithOp — slog-контекст запроса: операция доступна вложенным
// вызовам через контекст.
func contextWithOp(ctx context.Context, op string) context.Context {
	return context.WithValue(ctx, opContextKey{}, op)
}

// responseWriter — обёртка для статуса, кода ошибки домена и защиты от
// повторной записи заголовка (recover после частичной записи ответа).
type responseWriter struct {
	http.ResponseWriter
	status  int
	errCode domain.Code
	wrote   bool
}

// WriteHeader записывает статус один раз: повторный вызов игнорируется
// целиком (включая нижележащий writer — без superfluous WriteHeader);
// защита собственного учёта и recover после частичной записи ответа.
func (w *responseWriter) WriteHeader(status int) {
	if w.wrote {
		return
	}
	w.status = status
	w.wrote = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *responseWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.status = http.StatusOK
		w.wrote = true
	}
	return w.ResponseWriter.Write(b)
}

// fail — метка ошибки домена для метрик и журнала.
func (w *responseWriter) fail(code domain.Code) { w.errCode = code }

// ServeHTTP — диспетчер: сопоставление пути и метода, slog-контекст
// запроса, хук метрик; JSON-модель ошибок — на всех ответах.
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rw := &responseWriter{ResponseWriter: w, status: http.StatusOK}
	start := time.Now()
	op := "unknown"
	defer func() {
		if rec := recover(); rec != nil {
			a.log.Error("паника обработки запроса", "op", op, "method", r.Method,
				"path", r.URL.Path, "panic", rec)
			if !rw.wrote {
				a.writeError(rw, r, http.StatusInternalServerError, domain.CodeInternal, domain.MsgApiPanic)
			}
			rw.fail(domain.CodeInternal)
		}
		a.observe(r, rw, op, start)
	}()

	segments := splitPath(r.URL.Path)
	var params map[string]string
	pathMatched := false
	var handler route
	for _, rt := range a.activeRoutes() {
		m, ok := matchRoute(rt, segments)
		if !ok {
			continue
		}
		pathMatched = true
		if rt.method == r.Method {
			handler, params = rt, m
			break
		}
	}
	switch {
	case handler.handler != nil:
		op = handler.op
		handler.handler(a, rw, r.WithContext(contextWithOp(r.Context(), op)), params)
	case pathMatched:
		w.Header().Set("Allow", strings.Join(a.allowedMethods(segments), ", "))
		a.writeError(rw, r, http.StatusMethodNotAllowed, domain.CodeMethodNotAllowed, domain.MsgApiMethodNotAllowed)
	default:
		a.writeError(rw, r, http.StatusNotFound, domain.CodeNotFound, domain.MsgApiRouteNotFound)
	}
}

// observe — журнал запроса и метрики: уровень по статусу (2xx — info,
// 4xx — warn, 5xx — error).
func (a *API) observe(r *http.Request, rw *responseWriter, op string, start time.Time) {
	d := time.Since(start)
	level := slog.LevelInfo
	switch {
	case rw.status >= 500:
		level = slog.LevelError
	case rw.status >= 400:
		level = slog.LevelWarn
	}
	a.log.LogAttrs(r.Context(), level, "REST запрос",
		slog.String("op", op),
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
		slog.Int("status", rw.status),
		slog.String("error_code", string(rw.errCode)),
		slog.Duration("duration", d),
	)
	if a.metrics != nil {
		a.metrics.Observe(op, rw.status, string(rw.errCode), d)
	}
}

// splitPath — непустые сегменты пути.
func splitPath(path string) []string {
	parts := strings.Split(path, "/")
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// matchRoute сопоставляет сегменты пути с шаблоном маршрута (сегменты
// шаблона предразобраны в routes); параметры — раскодированные сегменты
// URL (обозначения с «/» прямым путём не адресуются —
// docs/plan/04-module-functionality.md §2).
func matchRoute(rt route, segments []string) (map[string]string, bool) {
	if len(rt.segs) != len(segments) {
		return nil, false
	}
	var params map[string]string
	for i, seg := range rt.segs {
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			if params == nil {
				params = make(map[string]string, 2)
			}
			params[seg[1:len(seg)-1]] = segments[i]
			continue
		}
		if seg != segments[i] {
			return nil, false
		}
	}
	return params, true
}

// allowedMethods — методы маршрутов, совпадающих путём (заголовок Allow).
func (a *API) allowedMethods(segments []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, rt := range a.activeRoutes() {
		if _, ok := matchRoute(rt, segments); ok && !seen[rt.method] {
			seen[rt.method] = true
			out = append(out, rt.method)
		}
	}
	slices.Sort(out)
	return out
}

// errorBody — модель ошибки REST (docs/plan/04-module-functionality.md §2):
// машиночитаемый код и текст сообщения.
type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// writeJSON — JSON-ответ (UTF-8).
func writeJSON(w *responseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	// Ошибка кодирования после заголовка не перезаписывает статус;
	// фиксируется журналом диспетчера только при панике.
	_ = json.NewEncoder(w).Encode(v)
}

// writeError — транспортная ошибка с кодом домена: текст — каталог
// сообщений по локали запроса (D9); Vary: Accept-Language — текст
// сообщения локализован (кэш не хранит представления чужой локали).
func (a *API) writeError(w *responseWriter, r *http.Request, status int, code domain.Code, id domain.MsgID, args ...any) {
	w.fail(code)
	varyLanguage(w)
	writeJSON(w, status, errorBody{
		Code:    string(code),
		Message: i18n.Message(requestLang(r), string(id), args...),
	})
}

// writeDomainErr — ожидаемая ошибка домена: статус по коду и контексту
// (inQuery — параметры/путь запроса, иначе — тело записи POST/PUT);
// текст — каталог сообщений по локали запроса (D9). Внутренняя ошибка
// несёт технические детали аргументами (сбой обслуживания, DDL) — наружу
// фиксированный текст и журнал, как у неожидаемых ошибок.
func (a *API) writeDomainErr(w *responseWriter, r *http.Request, err error, inQuery bool) {
	de, ok := domain.AsError(err)
	if !ok {
		a.writeErr(w, r, err)
		return
	}
	if de.Code == domain.CodeInternal {
		a.writeErr(w, r, err)
		return
	}
	w.fail(de.Code)
	varyLanguage(w)
	writeJSON(w, statusFor(de.Code, inQuery), errorBody{
		Code:    string(de.Code),
		Message: i18n.Message(requestLang(r), string(de.MsgID), de.Args...),
	})
}

// writeErr — неожидаемая ошибка: 500 internal_error с фиксированным
// текстом по локали запроса, как соседние ошибки (D9; технический
// текст — только в журнале error уровня; наружу детали инфраструктуры
// не отдаются), журнал error.
func (a *API) writeErr(w *responseWriter, r *http.Request, err error) {
	a.log.Error("непредвиденная ошибка REST", "error", err)
	w.fail(domain.CodeInternal)
	varyLanguage(w)
	writeJSON(w, http.StatusInternalServerError, errorBody{
		Code:    string(domain.CodeInternal),
		Message: i18n.Message(requestLang(r), string(domain.MsgApiPanic)),
	})
}

// statusFor — HTTP-статус по коду ошибки (план 04 §2: 400/404/405/409/422/500).
// Контекст query: ошибки параметров запроса и пути — 400 (фильтр по
// неприменимому параметру — 400 по плану), включая семантику обозначения
// в параметрах запроса (GET /parse: неоднозначный/неподдерживаемый класс,
// хвост мощности, несоответствие системе/классу — вход пользователя,
// а не семантика хранимой записи); контекст body: синтаксис
// тела — 400, конфликт — 409, семантика записи — 422. Инфраструктурные
// коды (недоступная база, DDL, сидирование, внутренняя ошибка) — 500
// независимо от контекста.
func statusFor(code domain.Code, inQuery bool) int {
	switch code {
	case domain.CodeNotFound, domain.CodeVariantNotFound:
		return http.StatusNotFound
	case domain.CodeAlreadyExists, domain.CodeRecordConflict, domain.CodeAddConflict, domain.CodeVariantConflict:
		return http.StatusConflict
	case domain.CodeSourceInUse:
		return http.StatusConflict
	case domain.CodeSchemaVersionMismatch, domain.CodeDatabaseNotInitialized,
		domain.CodeInternal, domain.CodeStorageOpenFailed,
		domain.CodeStorageDDLFailed, domain.CodeSeedFailed:
		return http.StatusInternalServerError
	case domain.CodeInvalidImportFile:
		return http.StatusBadRequest
	}
	if inQuery {
		switch code {
		case domain.CodeValidationFailed,
			domain.CodeUnknownParameter, domain.CodeUnknownAttribute, domain.CodeUnknownCondition,
			domain.CodeParameterNotApplicable, domain.CodeAttributeNotApplicable,
			domain.CodeInvalidDesignation,
			domain.CodeKindAmbiguous, domain.CodeKindNotSupported,
			domain.CodePowerSuffix, domain.CodeDesignationMismatch:
			return http.StatusBadRequest
		}
	}
	return http.StatusUnprocessableEntity
}

// catalogETag — сильный ETag снимка каталога: catalog_revision и локаль
// представления («catalog-<n>-<lang>»). Снимок локализуется (имена,
// символы единиц — D9), поэтому ETag идентифицирует конкретное
// представление, а не только версию данных (RFC 9110).
func catalogETag(rev int64, lang i18n.Language) string {
	return fmt.Sprintf(`"catalog-%d-%s"`, rev, lang)
}

// searchETag — сильный ETag страницы поиска и реестра источников:
// catalog_revision, data_revision, хэш канонической строки запроса и
// локаль представления («data-<c>-<d>-<hash>-<lang>»): имена параметров
// отсортированы, пары name=value через «&» (повторяемый параметр id входит
// каждым значением — id=1&id=2; порядок значим: без sort порядок выдачи
// следует порядку передачи id). Страница локализуется (D9) и несёт
// названия объектов каталога, в том числе хранимые (D14), поэтому ETag
// идентифицирует представление конкретного запроса, каталога и локали,
// а не любые фильтры с той же ревизией данных (RFC 9110); hash — FNV-1a 64.
func searchETag(catalogRev, dataRev int64, values url.Values, lang i18n.Language) string {
	names := slices.Sorted(maps.Keys(values))
	h := fnv.New64a()
	for i, name := range names {
		for j, v := range values[name] {
			if i > 0 || j > 0 {
				h.Write([]byte{'&'})
			}
			h.Write([]byte(name))
			h.Write([]byte{'='})
			h.Write([]byte(v))
		}
	}
	return fmt.Sprintf(`"data-%d-%d-%016x-%s"`, catalogRev, dataRev, h.Sum64(), lang)
}

// statsETag — сильный ETag фасетных агрегатов GET /stats?kind=:
// catalog_revision и data_revision (состав агрегатов фильтруется
// применимостью параметров каталога — двигается и каталожной
// ревизией), класс и локаль представления («stats-<c>-<d>-<kind>-<lang>»).
// Имена параметров агрегата не входят: ETag описывает всё представление
// ответа одним значением, а не выборку строк выдачи (в отличие от
// searchETag). Повторные заходы дашборда отсекаются 304 до
// агрегатного сканирования данных класса.
func statsETag(catalogRev, dataRev int64, kind string, lang i18n.Language) string {
	return fmt.Sprintf(`"stats-%d-%d-%s-%s"`, catalogRev, dataRev, kind, lang)
}

// etagMatch — If-None-Match совпадает с ETag (точное значение либо «*»).
func etagMatch(r *http.Request, etag string) bool {
	header := r.Header.Get("If-None-Match")
	if header == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "*" || part == etag || part == "W/"+etag {
			return true
		}
	}
	return false
}
