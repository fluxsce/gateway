package proxy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gateway/internal/gateway/constants"
	"gateway/internal/gateway/core"
	"gateway/internal/gateway/handler/proxy/asyncqueue"
	"gateway/internal/gateway/handler/service"
	"gateway/internal/gateway/logwrite"
	"gateway/internal/gateway/logwrite/types"
)

func TestAsyncForwardReturnsAcceptedBeforeUpstream(t *testing.T) {
	release := make(chan struct{})
	gotBody := make(chan string, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf, _ := io.ReadAll(r.Body)
		gotBody <- string(buf)
		<-release
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
	}))
	defer upstream.Close()

	manager := service.NewServiceManager()
	if err := manager.AddService(&service.ServiceConfig{
		ID:       "async-service",
		Name:     "async-service",
		Strategy: service.RoundRobin,
		Nodes: []*service.NodeConfig{{
			ID: "async-node", URL: upstream.URL, Weight: 1, Health: true, Enabled: true,
		}},
	}); err != nil {
		t.Fatalf("创建服务失败: %v", err)
	}
	httpProxy, err := NewHTTPProxy(ProxyConfig{
		Type:    ProxyTypeHTTP,
		Enabled: true,
		Name:    "async-proxy",
	}, manager)
	if err != nil {
		t.Fatalf("创建代理失败: %v", err)
	}
	defer httpProxy.Close()

	queue := asyncqueue.NewMemory()
	asyncqueue.SetDefault(queue)
	t.Cleanup(func() { asyncqueue.SetDefault(nil) })

	requestCtx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodPost, "http://gateway/hook", strings.NewReader("hello")).WithContext(requestCtx)
	recorder := httptest.NewRecorder()
	ctx := core.NewContext(recorder, request)
	ctx.SetServiceIDs([]string{"async-service"})
	ctx.Set(constants.ContextKeyGatewayInstanceID, "inst-async")
	ctx.Set(constants.ContextKeyAsyncForward, true)

	started := time.Now()
	if httpProxy.Handle(ctx) {
		t.Fatal("异步转发应结束处理器链")
	}
	cancel()
	if time.Since(started) > time.Second {
		t.Fatal("入队不应等待上游")
	}
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if queue.Len() != 1 {
		t.Fatalf("队列长度=%d", queue.Len())
	}
	select {
	case <-gotBody:
		t.Fatal("入队后不应立刻访问上游")
	default:
	}

	job, ok, err := queue.Claim(context.Background(), "inst-async", "node-a", time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim ok=%v err=%v", ok, err)
	}
	done := make(chan error, 1)
	go func() {
		done <- httpProxy.DispatchAsyncJob(job)
	}()
	select {
	case body := <-gotBody:
		if body != "hello" {
			t.Fatalf("上游正文=%q", body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("出队后上游没有收到请求")
	}
	close(release)
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}

type captureTraceWriter struct {
	cfg  *types.LogConfig
	mu   sync.Mutex
	logs []*types.BackendTraceLog
}

func (w *captureTraceWriter) Write(context.Context, *types.AccessLog) error { return nil }
func (w *captureTraceWriter) UpdateAccessLog(context.Context, *types.AccessLog) (int64, error) {
	return 0, nil
}
func (w *captureTraceWriter) PatchBackendStatus(context.Context, string, string, int, int) (int64, error) {
	return 0, nil
}
func (w *captureTraceWriter) BatchWrite(context.Context, []*types.AccessLog) error { return nil }
func (w *captureTraceWriter) WriteBackendTraceLog(_ context.Context, log *types.BackendTraceLog) error {
	w.mu.Lock()
	w.logs = append(w.logs, log)
	w.mu.Unlock()
	return nil
}
func (w *captureTraceWriter) BatchWriteBackendTraceLog(context.Context, []*types.BackendTraceLog) error {
	return nil
}
func (w *captureTraceWriter) Flush(context.Context) error { return nil }
func (w *captureTraceWriter) Close() error                { return nil }
func (w *captureTraceWriter) GetLogConfig() *types.LogConfig {
	return w.cfg
}

func TestAsyncDispatchKeepsRouteClientAndTrace(t *testing.T) {
	var gotPath, gotForwarded string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotForwarded = r.Header.Get("X-Forwarded-For")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
	}))
	defer upstream.Close()

	manager := service.NewServiceManager()
	if err := manager.AddService(&service.ServiceConfig{
		ID:       "async-service",
		Name:     "async-service",
		Strategy: service.RoundRobin,
		Nodes: []*service.NodeConfig{{
			ID: "async-node", URL: upstream.URL, Weight: 1, Health: true, Enabled: true,
		}},
	}); err != nil {
		t.Fatalf("创建服务失败: %v", err)
	}
	httpProxy, err := NewHTTPProxy(ProxyConfig{Type: ProxyTypeHTTP, Enabled: true, Name: "async-proxy"}, manager)
	if err != nil {
		t.Fatalf("创建代理失败: %v", err)
	}
	defer httpProxy.Close()

	queue := asyncqueue.NewMemory()
	asyncqueue.SetDefault(queue)
	t.Cleanup(func() { asyncqueue.SetDefault(nil) })

	writer := &captureTraceWriter{cfg: &types.LogConfig{
		LogConfigID:        "log-async",
		RecordRequestBody:  "Y",
		RecordResponseBody: "Y",
		MaxBodySizeBytes:   1024,
	}}
	if err = logwrite.RegisterLogWriter("inst-trace", writer); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logwrite.UnregisterLogWriter("inst-trace") })

	request := httptest.NewRequest(http.MethodPost, "http://gateway/api/hook?from=caller", strings.NewReader("hello"))
	request.Host = "caller.example"
	request.RemoteAddr = "203.0.113.8:4321"
	recorder := httptest.NewRecorder()
	ctx := core.NewContext(recorder, request)
	ctx.SetServiceIDs([]string{"async-service"})
	ctx.Set(constants.ContextKeyGatewayInstanceID, "inst-trace")
	ctx.Set(constants.ContextKeyTenantID, "tenant-a")
	ctx.Set(constants.ContextKeyTraceID, "trace-async")
	ctx.Set(constants.ContextKeyAsyncForward, true)
	ctx.SetMatchedPath("/api")
	ctx.Set(constants.ContextKeyRouteStripPathPrefix, true)

	if httpProxy.Handle(ctx) {
		t.Fatal("异步转发应结束处理器链")
	}
	job, ok, err := queue.Claim(context.Background(), "inst-trace", "node-a", time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim ok=%v err=%v", ok, err)
	}
	if err = httpProxy.DispatchAsyncJob(job); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/hook" {
		t.Fatalf("上游路径=%s", gotPath)
	}
	if !strings.Contains(gotForwarded, "203.0.113.8") {
		t.Fatalf("X-Forwarded-For=%s", gotForwarded)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		writer.mu.Lock()
		logs := append([]*types.BackendTraceLog(nil), writer.logs...)
		writer.mu.Unlock()
		if len(logs) > 0 {
			log := logs[0]
			if log.TraceID != "trace-async" {
				t.Fatalf("traceId=%s", log.TraceID)
			}
			if log.ForwardPath != "/hook" {
				t.Fatalf("追踪路径=%s", log.ForwardPath)
			}
			if log.ForwardBody != "hello" || log.ResponseBody != "created" {
				t.Fatalf("请求体=%q 响应体=%q", log.ForwardBody, log.ResponseBody)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("没有写后端追踪")
}

func TestAsyncForwardUsesConfiguredStatus(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("入队前不应访问上游")
	}))
	defer upstream.Close()

	manager := service.NewServiceManager()
	if err := manager.AddService(&service.ServiceConfig{
		ID: "async-status", Name: "async-status", Strategy: service.RoundRobin,
		Nodes: []*service.NodeConfig{{ID: "n", URL: upstream.URL, Weight: 1, Health: true, Enabled: true}},
	}); err != nil {
		t.Fatal(err)
	}
	httpProxy, err := NewHTTPProxy(ProxyConfig{Type: ProxyTypeHTTP, Enabled: true, Name: "async-status"}, manager)
	if err != nil {
		t.Fatal(err)
	}
	defer httpProxy.Close()
	asyncqueue.SetDefault(asyncqueue.NewMemory())
	t.Cleanup(func() { asyncqueue.SetDefault(nil) })

	request := httptest.NewRequest(http.MethodPost, "http://gateway/hook", strings.NewReader("hello"))
	recorder := httptest.NewRecorder()
	ctx := core.NewContext(recorder, request)
	ctx.SetServiceIDs([]string{"async-status"})
	ctx.Set(constants.ContextKeyGatewayInstanceID, "inst-async")
	ctx.Set(constants.ContextKeyAsyncForward, true)
	ctx.Set(constants.ContextKeyAsyncStatus, 204)
	if httpProxy.Handle(ctx) {
		t.Fatal("异步转发应结束处理器链")
	}
	if recorder.Code != 204 {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestAsyncForwardUsesConfiguredBody(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("入队前不应访问上游")
	}))
	defer upstream.Close()

	manager := service.NewServiceManager()
	if err := manager.AddService(&service.ServiceConfig{
		ID: "async-body", Name: "async-body", Strategy: service.RoundRobin,
		Nodes: []*service.NodeConfig{{ID: "n", URL: upstream.URL, Weight: 1, Health: true, Enabled: true}},
	}); err != nil {
		t.Fatal(err)
	}
	httpProxy, err := NewHTTPProxy(ProxyConfig{Type: ProxyTypeHTTP, Enabled: true, Name: "async-body"}, manager)
	if err != nil {
		t.Fatal(err)
	}
	defer httpProxy.Close()
	asyncqueue.SetDefault(asyncqueue.NewMemory())
	t.Cleanup(func() { asyncqueue.SetDefault(nil) })

	request := httptest.NewRequest(http.MethodPost, "http://gateway/hook", strings.NewReader("hello"))
	recorder := httptest.NewRecorder()
	ctx := core.NewContext(recorder, request)
	ctx.SetServiceIDs([]string{"async-body"})
	ctx.Set(constants.ContextKeyGatewayInstanceID, "inst-async")
	ctx.Set(constants.ContextKeyTraceID, "trace-body")
	ctx.Set(constants.ContextKeyAsyncForward, true)
	ctx.Set(constants.ContextKeyAsyncBody, `{"accepted":true,"traceId":"${traceId}","path":"${path}"}`)
	if httpProxy.Handle(ctx) {
		t.Fatal("异步转发应结束处理器链")
	}
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	got := recorder.Body.String()
	if !strings.Contains(got, `"traceId":"trace-body"`) || !strings.Contains(got, `"path":"http://gateway/hook"`) {
		t.Fatalf("body=%s", got)
	}
	if !strings.Contains(recorder.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("content-type=%s", recorder.Header().Get("Content-Type"))
	}
}

func TestAsyncForwardRecordsMainLogBodies(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("入队前不应访问上游")
	}))
	defer upstream.Close()

	manager := service.NewServiceManager()
	if err := manager.AddService(&service.ServiceConfig{
		ID: "async-log-body", Name: "async-log-body", Strategy: service.RoundRobin,
		Nodes: []*service.NodeConfig{{ID: "n", URL: upstream.URL, Weight: 1, Health: true, Enabled: true}},
	}); err != nil {
		t.Fatal(err)
	}
	httpProxy, err := NewHTTPProxy(ProxyConfig{Type: ProxyTypeHTTP, Enabled: true, Name: "async-log-body"}, manager)
	if err != nil {
		t.Fatal(err)
	}
	defer httpProxy.Close()
	asyncqueue.SetDefault(asyncqueue.NewMemory())
	t.Cleanup(func() { asyncqueue.SetDefault(nil) })

	payload := []byte(`{"orderId":"keyword-async-body"}`)
	request := httptest.NewRequest(http.MethodPost, "http://gateway/hook", strings.NewReader(string(payload)))
	recorder := httptest.NewRecorder()
	ctx := core.NewContext(recorder, request)
	ctx.SetServiceIDs([]string{"async-log-body"})
	ctx.Set(constants.ContextKeyGatewayInstanceID, "inst-async")
	ctx.Set(constants.ContextKeyAsyncForward, true)
	ctx.SetLogConfig(&types.LogConfig{
		RecordRequestBody:  "Y",
		RecordResponseBody: "Y",
		MaxBodySizeBytes:   8,
	})

	if httpProxy.Handle(ctx) {
		t.Fatal("异步转发应结束处理器链")
	}
	gotReq, ok := ctx.Get("request_body")
	if !ok {
		t.Fatal("开启记录请求体时应写入 request_body")
	}
	storedReq, _ := gotReq.([]byte)
	if string(storedReq) != string(payload) {
		t.Fatalf("request_body 应是完整入队正文, 截断留给写库, got %q", storedReq)
	}
	gotResp, ok := ctx.Get("response_body")
	if !ok {
		t.Fatal("开启记录响应体时应写入 response_body")
	}
	storedResp, _ := gotResp.([]byte)
	if string(storedResp) != recorder.Body.String() {
		t.Fatalf("response_body=%q recorder=%q", storedResp, recorder.Body.String())
	}
}

func TestAsyncForwardSkipsMainLogBodiesWhenDisabled(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer upstream.Close()

	manager := service.NewServiceManager()
	if err := manager.AddService(&service.ServiceConfig{
		ID: "async-log-skip", Name: "async-log-skip", Strategy: service.RoundRobin,
		Nodes: []*service.NodeConfig{{ID: "n", URL: upstream.URL, Weight: 1, Health: true, Enabled: true}},
	}); err != nil {
		t.Fatal(err)
	}
	httpProxy, err := NewHTTPProxy(ProxyConfig{Type: ProxyTypeHTTP, Enabled: true, Name: "async-log-skip"}, manager)
	if err != nil {
		t.Fatal(err)
	}
	defer httpProxy.Close()
	asyncqueue.SetDefault(asyncqueue.NewMemory())
	t.Cleanup(func() { asyncqueue.SetDefault(nil) })

	request := httptest.NewRequest(http.MethodPost, "http://gateway/hook", strings.NewReader("hello"))
	ctx := core.NewContext(httptest.NewRecorder(), request)
	ctx.SetServiceIDs([]string{"async-log-skip"})
	ctx.Set(constants.ContextKeyGatewayInstanceID, "inst-async")
	ctx.Set(constants.ContextKeyAsyncForward, true)
	ctx.SetLogConfig(&types.LogConfig{RecordRequestBody: "N", RecordResponseBody: "N"})

	if httpProxy.Handle(ctx) {
		t.Fatal("异步转发应结束处理器链")
	}
	if _, ok := ctx.Get("request_body"); ok {
		t.Fatal("未开启记录请求体时不应写入 request_body")
	}
	if _, ok := ctx.Get("response_body"); ok {
		t.Fatal("未开启记录响应体时不应写入 response_body")
	}
}
