package ragchannel

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"

	"nextrag--git/core"
)

// nowT 是固定时间，避免测试断言受到 time.Now 影响。
var nowT = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

var channelUserCols = []string{"id", "tenant_id", "channel_id", "external_user_id", "nickname", "bound_user_id", "created_at", "updated_at"}

func newChannelUserSvc(t *testing.T) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(gormmysql.New(gormmysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true})
	if err != nil {
		t.Fatal(err)
	}
	return NewService(db, newMemCache(t)), mock
}

func newChannelUserRouter(h *Handler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	e := gin.New()
	e.GET("/ragchannels/:id/users", h.ListUsers)
	e.GET("/ragchannels/:id/users/:userId", h.GetUser)
	e.PUT("/ragchannels/:id/users/:userId", h.UpdateUser)
	e.DELETE("/ragchannels/:id/users/:userId", h.DeleteUser)
	e.DELETE("/ragchannels/:id/users", h.DeleteUsers)
	return e
}

func expectChannelFound(mock sqlmock.Sqlmock, id int64) {
	mock.ExpectQuery("SELECT .* FROM `biz_rag_channel`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "tenant_id", "name", "provider", "enabled"}).
			AddRow(id, 1, "ch", ProviderWecom, true))
}

func expectChannelMissing(mock sqlmock.Sqlmock) {
	mock.ExpectQuery("SELECT .* FROM `biz_rag_channel`").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
}

func doJSONRequest(t *testing.T, e *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)
	return w
}

func doPlainRequest(t *testing.T, e *gin.Engine, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(nil))
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)
	return w
}

func decodeEnvelope(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()
	var env struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("解析响应失败: %v (%s)", err, w.Body.String())
	}
	if env.Code != 0 {
		t.Fatalf("code = %d, message = %s", env.Code, env.Message)
	}
	if err := json.Unmarshal(env.Data, v); err != nil {
		t.Fatalf("解析 data 失败: %v (%s)", err, env.Data)
	}
}

// TestListChannelUsersKeywordAndPaging 覆盖列表分页与关键字：渠道存在校验 + count + find 三条 SQL。
func TestListChannelUsersKeywordAndPaging(t *testing.T) {
	svc, mock := newChannelUserSvc(t)
	e := newChannelUserRouter(NewHandler(svc))

	expectChannelFound(mock, 5)
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `biz_rag_channel_user`").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectQuery("SELECT .* FROM `biz_rag_channel_user`").
		WillReturnRows(sqlmock.NewRows(channelUserCols).
			AddRow(101, 1, 5, "openid-1", "张三", 9001, nowT, nowT).
			AddRow(102, 1, 5, "openid-2", "李四", 0, nowT, nowT))

	w := doPlainRequest(t, e, http.MethodGet, "/ragchannels/5/users?keyword=zhang&page=1&pageSize=10")
	if w.Code != http.StatusOK {
		t.Fatalf("列表 code = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	var page struct {
		List     []UserView `json:"list"`
		Total    int64      `json:"total"`
		Page     int        `json:"page"`
		PageSize int        `json:"pageSize"`
	}
	decodeEnvelope(t, w, &page)
	if page.Total != 2 || page.Page != 1 || page.PageSize != 10 {
		t.Fatalf("分页元数据不符: %+v", page)
	}
	if len(page.List) != 2 {
		t.Fatalf("列表条数 = %d, want 2", len(page.List))
	}
	first := page.List[0]
	if first.ID != 101 || first.ChannelID != 5 || first.ExternalUserID != "openid-1" || first.Nickname != "张三" || first.BoundUserID != 9001 {
		t.Fatalf("首条内容不符: %+v", first)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未满足的期望: %v", err)
	}
}

// TestListChannelUsersChannelNotFound 未知渠道列表 → 404。
func TestListChannelUsersChannelNotFound(t *testing.T) {
	svc, mock := newChannelUserSvc(t)
	e := newChannelUserRouter(NewHandler(svc))

	expectChannelMissing(mock)
	w := doPlainRequest(t, e, http.MethodGet, "/ragchannels/5/users")
	if w.Code != http.StatusNotFound {
		t.Fatalf("未知渠道列表 = %d, want 404 (%s)", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未满足的期望: %v", err)
	}
}

// TestGetChannelUserNotFound 详情 404：未知渠道 / 用户不属于该渠道。
func TestGetChannelUserNotFound(t *testing.T) {
	svc, mock := newChannelUserSvc(t)
	e := newChannelUserRouter(NewHandler(svc))

	// 未知渠道
	expectChannelMissing(mock)
	if w := doPlainRequest(t, e, http.MethodGet, "/ragchannels/5/users/101"); w.Code != http.StatusNotFound {
		t.Fatalf("未知渠道详情 = %d, want 404 (%s)", w.Code, w.Body.String())
	}

	// 用户不属于该渠道
	expectChannelFound(mock, 5)
	mock.ExpectQuery("SELECT .* FROM `biz_rag_channel_user`").
		WillReturnRows(sqlmock.NewRows(channelUserCols))
	if w := doPlainRequest(t, e, http.MethodGet, "/ragchannels/5/users/999"); w.Code != http.StatusNotFound {
		t.Fatalf("越权详情 = %d, want 404 (%s)", w.Code, w.Body.String())
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未满足的期望: %v", err)
	}
}

// TestSaveChannelUserInvalidBoundID 非法 boundUserId → 400（不发任何 SQL）。
func TestSaveChannelUserInvalidBoundID(t *testing.T) {
	svc, mock := newChannelUserSvc(t)
	e := newChannelUserRouter(NewHandler(svc))

	w := doJSONRequest(t, e, http.MethodPut, "/ragchannels/5/users/101", `{"boundUserId":"not-a-number"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("非法 boundUserId = %d, want 400 (%s)", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("应无 SQL 期望: %v", err)
	}
}

// TestSaveChannelUserBindsStationUser 维护绑定：改 bound_user_id + nickname 落库并回显。
func TestSaveChannelUserBindsStationUser(t *testing.T) {
	svc, mock := newChannelUserSvc(t)
	e := newChannelUserRouter(NewHandler(svc))

	expectChannelFound(mock, 5)
	mock.ExpectQuery("SELECT .* FROM `biz_rag_channel_user`").
		WillReturnRows(sqlmock.NewRows(channelUserCols).AddRow(101, 1, 5, "openid-1", "老昵称", 0, nowT, nowT))
	mock.ExpectExec("UPDATE `biz_rag_channel_user` SET").WillReturnResult(sqlmock.NewResult(0, 1))

	w := doJSONRequest(t, e, http.MethodPut, "/ragchannels/5/users/101", `{"boundUserId":"9001","nickname":"新昵称"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("保存 code = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	var v UserView
	decodeEnvelope(t, w, &v)
	if v.ID != 101 || v.ExternalUserID != "openid-1" || v.BoundUserID != 9001 || v.Nickname != "新昵称" {
		t.Fatalf("保存结果不符: %+v", v)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未满足的期望: %v", err)
	}
}

// TestSaveChannelUserNotFound 保存时用户不属于该渠道 → 404。
func TestSaveChannelUserNotFound(t *testing.T) {
	svc, mock := newChannelUserSvc(t)
	e := newChannelUserRouter(NewHandler(svc))

	expectChannelFound(mock, 5)
	mock.ExpectQuery("SELECT .* FROM `biz_rag_channel_user`").
		WillReturnRows(sqlmock.NewRows(channelUserCols))

	w := doJSONRequest(t, e, http.MethodPut, "/ragchannels/5/users/999", `{"nickname":"x"}`)
	if w.Code != http.StatusNotFound {
		t.Fatalf("保存越权 = %d, want 404 (%s)", w.Code, w.Body.String())
	}
}

// TestDeleteChannelUsersBadIDs 批量解绑缺 ids / 非法 ids → 400。
func TestDeleteChannelUsersBadIDs(t *testing.T) {
	svc, _ := newChannelUserSvc(t)
	e := newChannelUserRouter(NewHandler(svc))

	for _, path := range []string{
		"/ragchannels/5/users",
		"/ragchannels/5/users?ids=",
		"/ragchannels/5/users?ids=,",
		"/ragchannels/5/users?ids=abc",
	} {
		if w := doPlainRequest(t, e, http.MethodDelete, path); w.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400 (%s)", path, w.Code, w.Body.String())
		}
	}
}

// TestDeleteChannelUsersBatch 批量解绑成功：渠道存在校验 + 一条 DELETE。
func TestDeleteChannelUsersBatch(t *testing.T) {
	svc, mock := newChannelUserSvc(t)
	e := newChannelUserRouter(NewHandler(svc))

	expectChannelFound(mock, 5)
	mock.ExpectExec("DELETE FROM `biz_rag_channel_user`").WillReturnResult(sqlmock.NewResult(0, 2))

	w := doPlainRequest(t, e, http.MethodDelete, "/ragchannels/5/users?ids=101,102")
	if w.Code != http.StatusOK {
		t.Fatalf("批量解绑 = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未满足的期望: %v", err)
	}
}

// TestDeleteChannelUsersChannelNotFound 批量解绑未知渠道 → 404。
func TestDeleteChannelUsersChannelNotFound(t *testing.T) {
	svc, mock := newChannelUserSvc(t)
	e := newChannelUserRouter(NewHandler(svc))

	expectChannelMissing(mock)
	w := doPlainRequest(t, e, http.MethodDelete, "/ragchannels/5/users?ids=101")
	if w.Code != http.StatusNotFound {
		t.Fatalf("未知渠道批量解绑 = %d, want 404 (%s)", w.Code, w.Body.String())
	}
}

// TestDeleteChannelUserNotInChannel 单条解绑越权 → 404（渠道存在但用户不属于该渠道）。
func TestDeleteChannelUserNotInChannel(t *testing.T) {
	svc, mock := newChannelUserSvc(t)
	e := newChannelUserRouter(NewHandler(svc))

	expectChannelFound(mock, 5)
	mock.ExpectQuery("SELECT .* FROM `biz_rag_channel_user`").
		WillReturnRows(sqlmock.NewRows(channelUserCols))

	w := doPlainRequest(t, e, http.MethodDelete, "/ragchannels/5/users/999")
	if w.Code != http.StatusNotFound {
		t.Fatalf("单条越权解绑 = %d, want 404 (%s)", w.Code, w.Body.String())
	}
}

// TestChannelUserRoutesRegisterNoPanic 完整注册本模块路由（含新增的用户子路由）不应 panic。
func TestChannelUserRoutesRegisterNoPanic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	e := gin.New()
	api := e.Group("/api/v1")
	r := api.Group("", func(c *gin.Context) {})
	d := &core.Deps{Public: api}
	defer func() {
		if rec := recover(); rec != nil {
			t.Fatalf("register panic: %v", rec)
		}
	}()
	module{}.Register(r, d)

	want := map[string]bool{
		"GET /api/v1/ragchannels/:id/users":            false,
		"GET /api/v1/ragchannels/:id/users/:userId":    false,
		"PUT /api/v1/ragchannels/:id/users/:userId":    false,
		"DELETE /api/v1/ragchannels/:id/users":         false,
		"DELETE /api/v1/ragchannels/:id/users/:userId": false,
	}
	for _, rt := range e.Routes() {
		key := rt.Method + " " + rt.Path
		if _, ok := want[key]; ok {
			want[key] = true
		}
	}
	for key, found := range want {
		if !found {
			t.Errorf("缺少路由: %s", key)
		}
	}
}
