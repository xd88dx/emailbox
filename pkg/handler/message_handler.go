package handler

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"emailbox/pkg/mailer"
	"emailbox/pkg/middleware"
	"emailbox/pkg/service"
	"emailbox/pkg/translate"

	"github.com/labstack/echo/v5"
)

type MessageHandler struct {
	service     *service.MessageService
	translation *service.TranslationService
}

func NewMessageHandler(s *service.MessageService, t *service.TranslationService) *MessageHandler {
	return &MessageHandler{service: s, translation: t}
}

// batchRequest 是批量标已读/删除的请求体。
type batchRequest struct {
	Items []mailer.MessageRef `json:"items"`
	// Mode 只有删除用到：move（移入已删除）或 purge（真删）。
	// 空值与非法值由 NormalizeDeleteMode 回落到 move。
	Mode string `json:"mode"`
}

// maxBatchItems 限制单次批量操作的条数。放开的话一个请求就能让远端调用跑几分钟，
// 期间连接一直占着——批量场景应该走 P4 的任务系统，不是同步接口。
const maxBatchItems = 200

func folderParam(c *echo.Context) mailer.Folder {
	folder := mailer.Folder(strings.TrimSpace(c.Request().URL.Query().Get("folder")))
	if folder == "" {
		return mailer.FolderInbox
	}
	return folder
}

func (h *MessageHandler) List(c *echo.Context) error {
	q := c.Request().URL.Query()
	opt := mailer.ListOptions{
		Folder: folderParam(c),
		Skip:   atoiOrZero(q.Get("skip")),
		Top:    atoiOrZero(q.Get("top")),
	}
	refresh := q.Get("refresh")
	force := refresh == "1" || refresh == "true"
	result, err := h.service.List(c.Request().Context(),
		c.Param("tenantID"), c.Param("accountID"), opt, force)
	if err != nil {
		return mailError(c, err)
	}
	return success(c, result, "获取成功")
}

func (h *MessageHandler) Detail(c *echo.Context) error {
	q := c.Request().URL.Query()
	detail, err := h.service.Detail(c.Request().Context(),
		c.Param("tenantID"), c.Param("accountID"),
		folderParam(c), c.Param("messageID"), q.Get("id_mode"))
	if err != nil {
		return mailError(c, err)
	}
	return success(c, detail, "获取成功")
}

// translateEvent 是推给前端的单帧译文。Final=false 表示后面可能还有
// 大模型的替换结果。
type translateEvent struct {
	Text      string `json:"text"`
	Engine    string `json:"engine"`
	Truncated bool   `json:"truncated"`
	Cached    bool   `json:"cached"`
	Final     bool   `json:"final"`
}

// TranslateStream 用 SSE 推送翻译:快引擎先到先显示,大模型结果到达后
// 再推一帧 Final=true 用于替换。预检失败仍返回普通 JSON 错误,
// 前端按 Content-Type 区分。
func (h *MessageHandler) TranslateStream(c *echo.Context) error {
	q := c.Request().URL.Query()
	events, err := h.translation.Stream(c.Request().Context(),
		c.Param("tenantID"), c.Param("accountID"),
		folderParam(c), c.Param("messageID"), q.Get("id_mode"))
	if err != nil {
		return translateError(c, err)
	}

	w, werr := NewSSEWriter(c)
	if werr != nil {
		slog.Warn("翻译流未能取消写超时", "error", werr)
	}
	ticker := time.NewTicker(SSEKeepaliveInterval)
	defer ticker.Stop()

	var id int64
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return nil
			}
			id++
			if ev.Err != nil {
				slog.Warn("翻译失败", "error", ev.Err)
				data, _ := json.Marshal(map[string]any{
					"code":    CodeTranslateUnavailable,
					"message": "翻译服务暂时不可用,请稍后重试",
				})
				if err := w.Send(id, "error", string(data)); err != nil {
					return nil
				}
				continue
			}
			data, _ := json.Marshal(translateEvent{
				Text:      ev.Result.Text,
				Engine:    ev.Result.Engine,
				Truncated: ev.Result.Truncated,
				Cached:    ev.Result.Cached,
				Final:     ev.Final,
			})
			if err := w.Send(id, "result", string(data)); err != nil {
				return nil
			}
		case <-ticker.C:
			if err := w.Keepalive(); err != nil {
				return nil
			}
		}
	}
}

func translateError(c *echo.Context, err error) error {
	switch {
	case errors.Is(err, translate.ErrUnavailable):
		return c.JSON(http.StatusBadGateway, map[string]any{
			"code":    CodeTranslateUnavailable,
			"data":    map[string]any{"error_kind": "translate_unavailable"},
			"message": err.Error(),
		})
	case errors.Is(err, translate.ErrEmptyText):
		return failure(c, http.StatusBadRequest, err)
	default:
		return mailError(c, err)
	}
}

func (h *MessageHandler) Attachment(c *echo.Context) error {
	q := c.Request().URL.Query()
	att, err := h.service.Attachment(c.Request().Context(),
		c.Param("tenantID"), c.Param("accountID"),
		folderParam(c), c.Param("messageID"), q.Get("id_mode"), c.Param("attachmentID"))
	if err != nil {
		return mailError(c, err)
	}
	return streamAttachment(c, att)
}

// AttachmentsZip 把一封信的全部附件打包下载。
func (h *MessageHandler) AttachmentsZip(c *echo.Context) error {
	q := c.Request().URL.Query()
	ctx := c.Request().Context()
	tenantID, accountID := c.Param("tenantID"), c.Param("accountID")
	folder, messageID, idMode := folderParam(c), c.Param("messageID"), q.Get("id_mode")

	detail, err := h.service.Detail(ctx, tenantID, accountID, folder, messageID, idMode)
	if err != nil {
		return mailError(c, err)
	}
	if len(detail.Attachments) == 0 {
		return failure(c, http.StatusNotFound, fmt.Errorf("这封邮件没有附件"))
	}

	c.Response().Header().Set(echo.HeaderContentType, "application/zip")
	c.Response().Header().Set(echo.HeaderContentDisposition,
		contentDisposition(safeDownloadName(detail.Subject)+".zip"))
	c.Response().WriteHeader(http.StatusOK)

	writer := zip.NewWriter(c.Response())
	defer func() { _ = writer.Close() }()

	used := make(map[string]int, len(detail.Attachments))
	var totalBytes int64
	for i, meta := range detail.Attachments {
		// 条目数与总大小上限：附件名与内容都来自上游，不设限时
		// 一封构造信能让服务端无限往响应里写数据。
		if i >= 100 || totalBytes > 200<<20 {
			break
		}
		att, err := h.service.Attachment(ctx, tenantID, accountID, folder, messageID, idMode, meta.ID)
		if err != nil {
			// 响应头已经发出去了，这里不能再改状态码。跳过取不到的那个，
			// 其余附件照样打包——半个压缩包比一个 500 有用。
			continue
		}
		entry, err := writer.Create(uniqueName(used, safeZipEntryName(att.Name)))
		if err != nil {
			closeAttachment(att)
			return nil
		}
		// 流式拷贝并按实际字节累计上限，Content/Body 两条路径同一口径。
		n, copyErr := copyAttachment(entry, att)
		totalBytes += n
		if copyErr != nil {
			return nil
		}
	}
	return nil
}

// safeZipEntryName 把附件名净化成安全的 ZIP 条目名。
// Graph 透传的附件名可含 ../../ 这类路径，解压端若不校验即 Zip Slip；
// 这里只保留基名并去掉控制字符，条目永远落在压缩包根目录。
func safeZipEntryName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	if name == "" || name == "." || name == ".." {
		return "attachment"
	}
	return name
}

// uniqueName 处理同名附件：一封信里出现两个 image.png 时，ZIP 里会互相覆盖。
func uniqueName(used map[string]int, name string) string {
	if name == "" {
		name = "attachment"
	}
	n := used[name]
	used[name] = n + 1
	if n == 0 {
		return name
	}
	ext := path.Ext(name)
	return fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), n, ext)
}

func (h *MessageHandler) MarkRead(c *echo.Context) error {
	return h.runBatch(c, func(
		ctx context.Context, tenantID, accountID string, items []mailer.MessageRef, _ mailer.DeleteMode,
	) (mailer.BatchResult, error) {
		return h.service.MarkRead(ctx, tenantID, accountID, items)
	})
}

func (h *MessageHandler) Delete(c *echo.Context) error {
	return h.runBatch(c, func(
		ctx context.Context, tenantID, accountID string, items []mailer.MessageRef, mode mailer.DeleteMode,
	) (mailer.BatchResult, error) {
		// API Key 删信锁死 move（移入已删除，可找回）：助手清垃圾误删
		// 不能变成不可逆损失。真删（purge）只留给网页端登录用户，
		// Key 传 mode=purge 也会被这里改回 move，不是靠调用方自觉。
		if middleware.APIKeyTenant(c) != "" {
			mode = mailer.DeleteModeMoveOnly
		}
		return h.service.Delete(ctx, tenantID, accountID, items, mode)
	})
}

func (h *MessageHandler) runBatch(
	c *echo.Context,
	run func(
		ctx context.Context, tenantID, accountID string, items []mailer.MessageRef, mode mailer.DeleteMode,
	) (mailer.BatchResult, error),
) error {
	var req batchRequest
	if err := c.Bind(&req); err != nil {
		return failure(c, http.StatusBadRequest, err)
	}
	if len(req.Items) == 0 {
		return failure(c, http.StatusBadRequest, fmt.Errorf("items 不能为空"))
	}
	if len(req.Items) > maxBatchItems {
		return failure(c, http.StatusBadRequest,
			fmt.Errorf("单次最多 %d 封，更多请用批量任务", maxBatchItems))
	}
	mode := mailer.NormalizeDeleteMode(req.Mode)
	result, err := run(c.Request().Context(), c.Param("tenantID"), c.Param("accountID"), req.Items, mode)
	if err != nil {
		return mailError(c, err)
	}
	return success(c, result, "操作完成")
}

// streamAttachment 把附件作为二进制流回传。
//
// 附件名完全由发件人控制，直接拼进响应头会造成头注入；
// 服务层已经净化过文件名，这里再按 RFC 5987 编码一次。
func streamAttachment(c *echo.Context, att *mailer.Attachment) error {
	contentType := att.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	h := c.Response().Header()
	h.Set(echo.HeaderContentDisposition, contentDisposition(safeDownloadName(att.Name)))
	// nosniff 防止浏览器把 text/plain 的附件当 HTML 渲染。
	h.Set("X-Content-Type-Options", "nosniff")
	if att.Body == nil {
		return c.Blob(http.StatusOK, contentType, att.Content)
	}
	defer func() { _ = att.Body.Close() }()
	h.Set(echo.HeaderContentType, contentType)
	if att.Size > 0 {
		h.Set(echo.HeaderContentLength, strconv.FormatInt(att.Size, 10))
	}
	c.Response().WriteHeader(http.StatusOK)
	// 边读上游边写响应，大附件不驻内存。拷贝中途失败时响应头已发出，
	// 只能截断——客户端会看到长度不足，比整包 500 更接近真实情况。
	_, _ = io.Copy(c.Response(), att.Body)
	return nil
}

// copyAttachment 把附件内容拷贝到 w（ZIP 条目），返回实际字节数，
// 并负责关闭 Body 流。
func copyAttachment(w io.Writer, att *mailer.Attachment) (int64, error) {
	if att.Body == nil {
		n, err := w.Write(att.Content)
		return int64(n), err
	}
	defer func() { _ = att.Body.Close() }()
	return io.Copy(w, att.Body)
}

func closeAttachment(att *mailer.Attachment) {
	if att != nil && att.Body != nil {
		_ = att.Body.Close()
	}
}

func contentDisposition(name string) string {
	// filename 给老客户端，filename* 给支持 RFC 5987 的，中文名靠后者。
	return fmt.Sprintf(`attachment; filename=%s; filename*=UTF-8''%s`,
		strconv.Quote(asciiFallback(name)), urlEscape(name))
}

// safeDownloadName 去掉换行与路径分隔符，避免响应头注入与路径穿越。
func safeDownloadName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n', 0:
			return -1
		case '/', '\\':
			return '_'
		default:
			return r
		}
	}, strings.TrimSpace(name))
	if name == "" {
		return "attachment"
	}
	return name
}

// asciiFallback 把非 ASCII 字符换成 _，供不支持 filename* 的客户端使用。
func asciiFallback(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || r > 0x7e || r == '"' {
			b.WriteByte('_')
			continue
		}
		b.WriteRune(r)
	}
	if b.Len() == 0 {
		return "attachment"
	}
	return b.String()
}

func urlEscape(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for _, c := range []byte(s) {
		if isUnreservedByte(c) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0x0f])
	}
	return b.String()
}

func isUnreservedByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	case c == '-' || c == '.' || c == '_' || c == '~':
		return true
	}
	return false
}
