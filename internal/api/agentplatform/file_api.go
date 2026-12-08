package agentplatform

import (
	"net/http"

	"github.com/gin-gonic/gin"

	commonapi "backend/internal/common/api"
	"backend/internal/service"
)

// FileAPI 管理面（调试台）的文件接口：
//
//	POST /api/file                 multipart：file + agentNo + conversationNo(可选)
//	GET  /api/file?agentNo=&conversationNo=
//	GET  /api/file/:no
//	GET  /api/file/:no/download    302 到短时效预签名地址（另存为原文件名）
//	DELETE /api/file/:no           删除（对象 + 记录）
type FileAPI struct {
	files *service.FileService
}

func NewFileAPI(files *service.FileService) *FileAPI { return &FileAPI{files: files} }

func (a *FileAPI) Register(g *gin.RouterGroup) {
	g.POST("/file", commonapi.Data(a.Upload))
	g.GET("/file", commonapi.Data(a.List))
	g.GET("/file/:no", commonapi.Data(a.Detail))
	g.GET("/file/:no/download", a.Download)
	g.DELETE("/file/:no", commonapi.Data(a.Delete))
}

func (a *FileAPI) Delete(c *gin.Context) (string, error) {
	if err := a.files.Delete(c.Request.Context(), c.Param("no")); err != nil {
		return "", err
	}
	return "ok", nil
}

func (a *FileAPI) Upload(c *gin.Context) (*service.FileOut, error) {
	// agentNo 可空：文件页上传的是平台公共文件，任何智能体都能引用
	agentNo := c.PostForm("agentNo")
	fh, err := c.FormFile("file")
	if err != nil {
		return nil, service.ErrInvalid("缺少文件字段 file")
	}
	if fh.Size > service.MaxFileBytes {
		return nil, service.ErrInvalid("文件超过 %dMB 上限", service.MaxFileBytes>>20)
	}
	f, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return a.files.Upload(c.Request.Context(), service.FileUploadIn{
		AgentNo: agentNo, ConversationNo: c.PostForm("conversationNo"), Source: "upload",
		Name: fh.Filename, MimeType: fh.Header.Get("Content-Type"), Body: f, CreatedBy: "console",
	})
}

func (a *FileAPI) List(c *gin.Context) ([]service.FileOut, error) {
	return a.files.List(c.Request.Context(), c.Query("agentNo"), c.Query("conversationNo"))
}

func (a *FileAPI) Detail(c *gin.Context) (*service.FileOut, error) {
	return a.files.Get(c.Request.Context(), c.Param("no"))
}

func (a *FileAPI) Download(c *gin.Context) {
	u, err := a.files.DownloadURL(c.Request.Context(), c.Param("no"))
	if err != nil {
		c.JSON(http.StatusNotFound, commonapi.Fail(err.Error()))
		return
	}
	c.Redirect(http.StatusFound, u)
}
