package proxy

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"gateway/internal/gateway/constants"
	"gateway/internal/gateway/core"
	"gateway/internal/gateway/handler/proxy/asyncqueue"
	"gateway/internal/gateway/handler/router"
	"gateway/internal/gateway/helper"
	"gateway/internal/gateway/logwrite"
	"gateway/pkg/config"
	"gateway/pkg/logger"
	"gateway/pkg/utils/random"
)

// asyncForwardDefaultTimeout 在路由和代理都没有总超时时，限制后台转发的最长等待。
const asyncForwardDefaultTimeout = 60 * time.Second

// asyncForwardSnapshot 入队时保存的请求快照。正文使用 base64，避免 JSON 截断二进制。
type asyncForwardSnapshot struct {
	Method          string                     `json:"method"`
	URL             string                     `json:"url"`
	Header          map[string][]string        `json:"header"`
	Body            string                     `json:"body"`
	ServiceIDs      []string                   `json:"serviceIds"`
	TimeoutMs       int64                      `json:"timeoutMs"`
	StripPath       bool                       `json:"stripPath"`
	RewritePath     string                     `json:"rewritePath"`
	RetryCount      int                        `json:"retryCount"`
	RetryIntervalMs int64                      `json:"retryIntervalMs"`
	Multi           *router.MultiServiceConfig `json:"multi,omitempty"`
	MatchedPath     string                     `json:"matchedPath,omitempty"`
	PrefixStripped  bool                       `json:"prefixStripped,omitempty"`
	Host            string                     `json:"host,omitempty"`
	RemoteAddr      string                     `json:"remoteAddr,omitempty"`
	TLS             bool                       `json:"tls,omitempty"`
	OriginalQuery   string                     `json:"originalQuery,omitempty"`
}

// asyncAcceptCapture 在写出接单响应时顺带留下正文，供主表 response_body 使用。
type asyncAcceptCapture struct {
	http.ResponseWriter
	buf bytes.Buffer
}

// Write 写出响应的同时追加捕获缓冲。
func (w *asyncAcceptCapture) Write(p []byte) (int, error) {
	if w == nil {
		return 0, nil
	}
	_, _ = w.buf.Write(p)
	if w.ResponseWriter == nil {
		return len(p), nil
	}
	return w.ResponseWriter.Write(p)
}

// discardResponseWriter 吃掉上游响应。调用方已经收到 202，上游正文只进入追踪日志。
type discardResponseWriter struct {
	header http.Header
}

func newDiscardResponseWriter() *discardResponseWriter {
	return &discardResponseWriter{header: make(http.Header)}
}

// Header 返回可写的响应头容器。
func (w *discardResponseWriter) Header() http.Header {
	return w.header
}

// WriteHeader 丢弃状态码。
func (w *discardResponseWriter) WriteHeader(int) {}

// Write 丢弃正文并报告全部写入。
func (w *discardResponseWriter) Write(p []byte) (int, error) {
	return len(p), nil
}

// acceptAsync 把请求写入持久队列后再按路由配置的状态码和报文返回。未配置状态码时是 202，未配置报文时是默认 JSON。队列不可用或写入失败时返回 503。
// 这里只入队。投递由进程级工作器按已登记实例抢占，不在这次请求里启动。
// 返回 true 表示本请求已结束。未开启异步转发时返回 false，继续同步转发。
func (h *HTTPProxy) acceptAsync(ctx *core.Context) bool {
	enabled, ok := ctx.GetBool(constants.ContextKeyAsyncForward)
	if !ok || !enabled || ctx == nil || ctx.Request == nil {
		return false
	}
	if len(ctx.GetServiceIDs()) == 0 {
		return false
	}

	body, err := readAsyncBody(ctx.Request)
	if err != nil {
		h.writeAsyncClientResponse(ctx, func() {
			ctx.Abort(http.StatusBadRequest, map[string]string{
				"error": err.Error(),
			})
		})
		return true
	}
	// 入队路径不再走同步转发的 CommitBody。开启记录请求体时先放到 request_body，
	// 否则主表访问日志为空，报文体关键字查询对异步请求失效。
	h.rememberAsyncRequestBody(ctx, body)

	timeout := h.resolveRequestTimeout(ctx)
	if timeout <= 0 {
		timeout = asyncForwardDefaultTimeout
	}
	job, err := buildAsyncJob(ctx, body, timeout)
	if err != nil {
		h.writeAsyncClientResponse(ctx, func() {
			ctx.Abort(http.StatusInternalServerError, map[string]string{
				"error": err.Error(),
			})
		})
		return true
	}
	queue := asyncqueue.Default()
	if queue == nil {
		h.writeAsyncClientResponse(ctx, func() {
			ctx.Abort(http.StatusServiceUnavailable, map[string]string{
				"error": "异步转发队列不可用",
			})
		})
		return true
	}
	writeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err = queue.Enqueue(writeCtx, job); err != nil {
		logger.Error("异步转发入队失败", "error", err.Error(), "traceId", job.TraceID)
		h.writeAsyncClientResponse(ctx, func() {
			ctx.Abort(http.StatusServiceUnavailable, map[string]string{
				"error": "异步转发入队失败",
			})
		})
		return true
	}

	path := jobPath(ctx.Request)
	status := asyncResponseStatus(ctx)
	h.writeAsyncClientResponse(ctx, func() {
		writeAsyncAccepted(ctx, status, path, job.TraceID)
	})
	logger.Info("异步转发已入队", "forwardId", job.ForwardID, "instanceId", job.InstanceID, "traceId", job.TraceID)
	return true
}

// rememberAsyncRequestBody 在开启记录请求体时把入队正文写入 request_body。
// 主表访问日志和报文体关键字查询都读这个键；截断仍由写库完成。
func (h *HTTPProxy) rememberAsyncRequestBody(ctx *core.Context, body []byte) {
	if h == nil || ctx == nil || !h.shouldRecordRequestBody(ctx) {
		return
	}
	ctx.Set("request_body", append([]byte(nil), body...))
}

// writeAsyncClientResponse 写出接单或失败响应。开启记录响应体时把实际写出的字节放到 response_body。
func (h *HTTPProxy) writeAsyncClientResponse(ctx *core.Context, write func()) {
	if write == nil {
		return
	}
	if ctx == nil || ctx.Writer == nil || h == nil || !h.shouldRecordResponseBody(ctx) {
		write()
		return
	}
	orig := ctx.Writer
	capture := &asyncAcceptCapture{ResponseWriter: orig}
	ctx.Writer = capture
	defer func() {
		ctx.Writer = orig
	}()
	write()
	if capture.buf.Len() > 0 {
		ctx.Set("response_body", append([]byte(nil), capture.buf.Bytes()...))
	}
}

// DispatchAsyncJob 按队列中的快照转发一次。供队列消费和测试调用。
func (h *HTTPProxy) DispatchAsyncJob(job asyncqueue.Job) error {
	if h == nil {
		return fmt.Errorf("代理未就绪")
	}
	var snap asyncForwardSnapshot
	if err := json.Unmarshal([]byte(job.Payload), &snap); err != nil {
		return fmt.Errorf("异步转发快照无法解析: %w", err)
	}
	rawBody, err := base64.StdEncoding.DecodeString(snap.Body)
	if err != nil {
		return fmt.Errorf("异步转发正文无法解析: %w", err)
	}
	timeout := job.Timeout
	if timeout <= 0 {
		timeout = time.Duration(snap.TimeoutMs) * time.Millisecond
	}
	if timeout <= 0 {
		timeout = asyncForwardDefaultTimeout
	}
	bg, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(bg, snap.Method, snap.URL, bytes.NewReader(rawBody))
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(rawBody))
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(rawBody)), nil
	}
	if snap.Host != "" {
		req.Host = snap.Host
	}
	if snap.RemoteAddr != "" {
		req.RemoteAddr = snap.RemoteAddr
	}
	if snap.TLS {
		req.TLS = &tls.ConnectionState{}
	}
	for name, values := range snap.Header {
		for _, value := range values {
			req.Header.Add(name, value)
		}
	}
	// 调用方上下文在返回 202 后已经结束。这里使用新的请求和超时，转发不随那次连接取消。
	worker := core.NewContext(newDiscardResponseWriter(), req)
	worker.SetServiceIDs(snap.ServiceIDs)
	worker.Set(constants.ContextKeyTraceID, job.TraceID)
	worker.Set(constants.ContextKeyGatewayInstanceID, job.InstanceID)
	worker.Set(constants.ContextKeyTenantID, job.TenantID)
	worker.SetMatchedPath(snap.MatchedPath)
	if snap.PrefixStripped {
		worker.Set(constants.ContextKeyPrefixStripped, true)
	}
	if snap.OriginalQuery != "" {
		worker.Set(constants.ContextKeyOriginalQueryString, snap.OriginalQuery)
	}
	attachAsyncLogConfig(worker, job.InstanceID)
	if snap.StripPath {
		worker.Set(constants.ContextKeyRouteStripPathPrefix, true)
	}
	if snap.RewritePath != "" {
		worker.Set(constants.ContextKeyRouteRewritePath, snap.RewritePath)
	}
	if timeout > 0 {
		worker.Set(constants.ContextKeyRouteTimeout, timeout)
	}
	if snap.RetryCount > 0 && snap.RetryIntervalMs > 0 {
		worker.Set(constants.ContextKeyRouteRetryCount, snap.RetryCount)
		worker.Set(constants.ContextKeyRouteRetryInterval, time.Duration(snap.RetryIntervalMs)*time.Millisecond)
	}
	if snap.Multi != nil {
		worker.Set(constants.ContextKeyMultiServiceConfig, snap.Multi)
	}
	handled := h.Handle(worker)
	if status, ok := worker.GetInt(constants.BackendStatusCode); ok && status > 0 {
		logwrite.PatchAccessLogBackendStatus(job.InstanceID, job.TenantID, job.TraceID, status, int(worker.GetMaxBackendDuration()))
	}
	if !handled && worker.HasErrors() {
		return worker.GetErrors()[0]
	}
	return nil
}

func buildAsyncJob(ctx *core.Context, body []byte, timeout time.Duration) (asyncqueue.Job, error) {
	header := make(map[string][]string, len(ctx.Request.Header))
	for name, values := range ctx.Request.Header {
		copied := make([]string, len(values))
		copy(copied, values)
		header[name] = copied
	}
	snap := asyncForwardSnapshot{
		Method:      ctx.Request.Method,
		URL:         jobPath(ctx.Request),
		Header:      header,
		Body:        base64.StdEncoding.EncodeToString(body),
		ServiceIDs:  append([]string(nil), ctx.GetServiceIDs()...),
		TimeoutMs:   timeout.Milliseconds(),
		StripPath:   false,
		RewritePath: "",
	}
	if strip, ok := ctx.GetBool(constants.ContextKeyRouteStripPathPrefix); ok {
		snap.StripPath = strip
	}
	if rewrite, ok := ctx.GetString(constants.ContextKeyRouteRewritePath); ok {
		snap.RewritePath = rewrite
	}
	if retries, ok := ctx.GetInt(constants.ContextKeyRouteRetryCount); ok {
		snap.RetryCount = retries
	}
	if value, exists := ctx.Get(constants.ContextKeyRouteRetryInterval); exists {
		if interval, ok := value.(time.Duration); ok {
			snap.RetryIntervalMs = interval.Milliseconds()
		}
	}
	if value, exists := ctx.Get(constants.ContextKeyMultiServiceConfig); exists {
		if multi, ok := value.(*router.MultiServiceConfig); ok {
			snap.Multi = multi
		}
	}
	snap.MatchedPath = ctx.GetMatchedPath()
	if stripped, ok := ctx.GetBool(constants.ContextKeyPrefixStripped); ok {
		snap.PrefixStripped = stripped
	}
	snap.Host = ctx.Request.Host
	snap.RemoteAddr = ctx.Request.RemoteAddr
	snap.TLS = ctx.Request.TLS != nil
	if query, ok := ctx.GetString(constants.ContextKeyOriginalQueryString); ok {
		snap.OriginalQuery = query
	} else if ctx.Request.URL != nil {
		snap.OriginalQuery = ctx.Request.URL.RawQuery
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return asyncqueue.Job{}, fmt.Errorf("编码异步转发快照失败: %w", err)
	}
	tenantID, _ := ctx.GetString(constants.ContextKeyTenantID)
	if tenantID == "" {
		tenantID = "default"
	}
	instanceID, _ := ctx.GetString(constants.ContextKeyGatewayInstanceID)
	if instanceID == "" {
		instanceID = "default"
	}
	traceID, _ := ctx.GetString(constants.ContextKeyTraceID)
	return asyncqueue.Job{
		TenantID:   tenantID,
		ForwardID:  random.Generate32BitRandomString(),
		InstanceID: instanceID,
		TraceID:    traceID,
		Owner:      config.GetNodeId(),
		Payload:    string(raw),
		Timeout:    timeout,
	}, nil
}

// attachAsyncLogConfig 把实例当前的日志配置放到投递上下文。
// 后端追踪仍用入队时的 traceId 关联访问日志；是否记录报文按这份配置决定。
func attachAsyncLogConfig(ctx *core.Context, instanceID string) {
	if ctx == nil || instanceID == "" {
		return
	}
	writer, err := logwrite.GetLogWriter(instanceID)
	if err != nil || writer == nil {
		return
	}
	cfg := writer.GetLogConfig()
	if cfg == nil {
		return
	}
	ctx.SetLogConfig(cfg)
	if cfg.LogConfigID != "" {
		ctx.Set(constants.ContextKeyLogConfigID, cfg.LogConfigID)
	}
}

func jobPath(req *http.Request) string {
	if req == nil || req.URL == nil {
		return "/"
	}
	if req.URL.Scheme != "" && req.URL.Host != "" {
		return req.URL.String()
	}
	path := req.URL.RequestURI()
	if path == "" {
		return "/"
	}
	return path
}

// asyncResponseStatus 读取路由写入的状态码。未设置或不在 100–599 时返回 202。
func asyncResponseStatus(ctx *core.Context) int {
	raw, ok := ctx.Get(constants.ContextKeyAsyncStatus)
	if !ok || raw == nil {
		return http.StatusAccepted
	}
	code := 0
	switch n := raw.(type) {
	case int:
		code = n
	case int64:
		code = int(n)
	case float64:
		code = int(n)
	default:
		return http.StatusAccepted
	}
	if code < 100 || code > 599 {
		return http.StatusAccepted
	}
	return code
}

// asyncResponseBodyMax 与路由校验一致。超长报文不回给调用方，改用默认 JSON。
const asyncResponseBodyMax = 32 * 1024

// writeAsyncAccepted 按配置报文回给调用方。报文为空时使用默认 JSON。
func writeAsyncAccepted(ctx *core.Context, status int, path, traceID string) {
	ctx.Set(constants.GatewayStatusCode, status)
	body := applyAsyncBodyTemplate(asyncResponseText(ctx), path, traceID)
	if body == "" || len(body) > asyncResponseBodyMax || strings.ContainsRune(body, 0) {
		ctx.JSON(status, helper.BuildGatewayResponse("ACCEPTED", "Accepted", "", path, traceID))
		return
	}
	if json.Valid([]byte(body)) {
		ctx.JSON(status, json.RawMessage(body))
		return
	}
	ctx.String(status, "%s", body)
}

// asyncResponseText 读取路由写入的报文。
func asyncResponseText(ctx *core.Context) string {
	raw, ok := ctx.Get(constants.ContextKeyAsyncBody)
	if !ok || raw == nil {
		return ""
	}
	text, ok := raw.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

// applyAsyncBodyTemplate 替换报文里的 ${traceId} 和 ${path}。
// 报文本身是 JSON 时，替换值按 JSON 字符串转义，避免引号把报文拆开。
func applyAsyncBodyTemplate(body, path, traceID string) string {
	if body == "" {
		return ""
	}
	if json.Valid([]byte(body)) {
		return strings.NewReplacer("${traceId}", jsonStringContent(traceID), "${path}", jsonStringContent(path)).Replace(body)
	}
	return strings.NewReplacer("${traceId}", traceID, "${path}", path).Replace(body)
}

// jsonStringContent 返回 JSON 字符串字面量去掉首尾引号后的内容。
func jsonStringContent(value string) string {
	raw, err := json.Marshal(value)
	if err != nil || len(raw) < 2 {
		return ""
	}
	return string(raw[1 : len(raw)-1])
}

// readAsyncBody 在入队之前读完正文。读取失败时返回错误。
func readAsyncBody(req *http.Request) ([]byte, error) {
	if req == nil || req.Body == nil || req.Body == http.NoBody {
		return nil, nil
	}
	defer req.Body.Close()
	buf, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, fmt.Errorf("读取异步转发请求体失败: %w", err)
	}
	return buf, nil
}
