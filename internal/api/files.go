package api

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"backend/internal/service"
)

// FilesAPI 调用方与集群内部的文件接口（不走 /api 包装）：
//
//	POST /v1/files        业务调用方上传（Authorization: Bearer <智能体token>，multipart file，可带 conversation_no）
//	                       返回 {id, filename, bytes, mime_type}，id 即文件编号，聊天消息里用
//	                       {"type":"file","file":{"file_id":"FIL…"}} 引用
//	POST /internal/files  extra 回传工具产出文件（X-Internal-Token；multipart file + agentNo/conversationNo/runNo/tool）
type FilesAPI struct {
	files   *service.FileService
	gateway *service.GatewayService
	token   string
}

func NewFilesAPI(files *service.FileService, gateway *service.GatewayService, internalToken string) *FilesAPI {
	return &FilesAPI{files: files, gateway: gateway, token: internalToken}
}

func (a *FilesAPI) Register(r *gin.Engine) {
	r.POST("/v1/files", a.Upload)
	r.POST("/internal/files", a.InternalUpload)
}

func openAIError(c *gin.Context, status int, msg string) {
	c.JSON(status, gin.H{"error": gin.H{"message": msg, "type": "invalid_request_error"}})
}

func (a *FilesAPI) Upload(c *gin.Context) {
	token := strings.TrimSpace(strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer"))
	if token == "" {
		openAIError(c, http.StatusUnauthorized, "缺少调用凭证：Authorization: Bearer <智能体token>")
		return
	}
	agentNo, err := a.gateway.AgentNoByToken(c.Request.Context(), token)
	if err != nil {
		openAIError(c, http.StatusUnauthorized, err.Error())
		return
	}
	out, status, err := a.save(c, service.FileUploadIn{
		AgentNo: agentNo, ConversationNo: c.PostForm("conversation_no"), Source: "upload", CreatedBy: "api",
	})
	if err != nil {
		openAIError(c, status, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": out.FileNo, "object": "file", "filename": out.Name,
		"bytes": out.SizeBytes, "mime_type": out.MimeType, "created_at": out.CreatedAt})
}

func (a *FilesAPI) InternalUpload(c *gin.Context) {
	if a.token != "" &&
		subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Internal-Token")), []byte(a.token)) != 1 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "internal token mismatch"})
		return
	}
	out, status, err := a.save(c, service.FileUploadIn{
		AgentNo: c.PostForm("agentNo"), ConversationNo: c.PostForm("conversationNo"), RunNo: c.PostForm("runNo"),
		Source: "output", CreatedBy: c.PostForm("tool"),
	})
	if err != nil {
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, out)
}

func (a *FilesAPI) save(c *gin.Context, in service.FileUploadIn) (*service.FileOut, int, error) {
	fh, err := c.FormFile("file")
	if err != nil {
		return nil, http.StatusBadRequest, service.ErrInvalid("缺少文件字段 file")
	}
	if fh.Size > service.MaxFileBytes {
		return nil, http.StatusRequestEntityTooLarge, service.ErrInvalid("文件超过 %dMB 上限", service.MaxFileBytes>>20)
	}
	f, err := fh.Open()
	if err != nil {
		return nil, http.StatusBadRequest, err
	}
	defer f.Close()
	in.Name = fh.Filename
	in.MimeType = fh.Header.Get("Content-Type")
	in.Body = f
	out, err := a.files.Upload(c.Request.Context(), in)
	if err != nil {
		return nil, http.StatusBadRequest, err
	}
	return out, http.StatusOK, nil
}
