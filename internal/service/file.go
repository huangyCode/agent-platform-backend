package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"backend/internal/client/objectstore"
	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
	"backend/internal/enum"
	"backend/internal/util/generateNoUtil"
)

// 多模态文件模块。
//
// 存取：正文进对象存储 ap-files/{agentNo}/{fileNo}/{文件名}，ap_file 记元数据。
// 分发：一律给短时效预签名地址——浏览器下载 / worker 取图用 public 地址，沙箱用沙箱网络地址。
// 模型和工具参数里只出现文件编号（FIL…），不出现地址和凭证。

const (
	MaxFileBytes = 50 << 20 // 单文件 50MB
	// 预签名地址有效期：覆盖一次运行（含慢工具）即可，过期即失效
	fileURLTTL = 30 * time.Minute
)

type FileService struct {
	files *mapper.FileMapper
	store *objectstore.FileStore
}

func NewFileService(files *mapper.FileMapper, store *objectstore.FileStore) *FileService {
	return &FileService{files: files, store: store}
}

type FileUploadIn struct {
	AgentNo        string
	ConversationNo string
	RunNo          string
	Source         string // upload / output
	Name           string
	MimeType       string // 空=按扩展名和内容推断
	Body           io.Reader
	CreatedBy      string
}

type FileOut struct {
	FileNo         string `json:"fileNo"`
	AgentNo        string `json:"agentNo"`
	ConversationNo string `json:"conversationNo"`
	RunNo          string `json:"runNo,omitempty"`
	Source         string `json:"source"`
	Name           string `json:"name"`
	MimeType       string `json:"mimeType"`
	SizeBytes      int64  `json:"sizeBytes"`
	Sha256         string `json:"sha256"`
	CreatedBy      string `json:"createdBy"`
	CreatedAt      string `json:"createdAt"`
}

func toFileOut(f entity.File) FileOut {
	return FileOut{FileNo: f.FileNo, AgentNo: f.AgentNo, ConversationNo: f.ConversationNo, RunNo: f.RunNo,
		Source: f.Source, Name: f.Name, MimeType: f.MimeType, SizeBytes: f.SizeBytes, Sha256: f.Sha256,
		CreatedBy: f.CreatedBy, CreatedAt: f.CreatedAt.Format(time.RFC3339)}
}

// extMime 常见办公 / 图纸格式按扩展名定类型——浏览器上传时常给 application/octet-stream，
// 内容嗅探也认不出 xlsx（本质是 zip）。
var extMime = map[string]string{
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".xls":  "application/vnd.ms-excel",
	".csv":  "text/csv",
	".pdf":  "application/pdf",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
	".gif":  "image/gif",
	".txt":  "text/plain",
	".md":   "text/markdown",
	".json": "application/json",
	".dxf":  "image/vnd.dxf",
}

func detectMime(name, declared string, head []byte) string {
	if m, ok := extMime[strings.ToLower(path.Ext(name))]; ok {
		return m
	}
	if declared != "" && declared != "application/octet-stream" {
		if mt, _, err := mime.ParseMediaType(declared); err == nil {
			return mt
		}
	}
	mt, _, _ := mime.ParseMediaType(http.DetectContentType(head))
	return mt
}

// cleanName 只留文件名本体，去掉路径分隔符和控制字符，防止 object key 被拼出目录穿越。
func cleanName(name string) string {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" {
		name = "file"
	}
	if len([]rune(name)) > 120 {
		r := []rune(name)
		name = string(r[len(r)-120:])
	}
	return name
}

func (s *FileService) Upload(ctx context.Context, in FileUploadIn) (*FileOut, error) {
	data, err := io.ReadAll(io.LimitReader(in.Body, MaxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取上传内容失败: %w", err)
	}
	if len(data) == 0 {
		return nil, ErrInvalid("文件是空的")
	}
	if len(data) > MaxFileBytes {
		return nil, ErrInvalid("文件超过 %dMB 上限", MaxFileBytes>>20)
	}
	name := cleanName(in.Name)
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	mt := detectMime(name, in.MimeType, head)
	sum := sha256.Sum256(data)
	no := generateNoUtil.New(enum.NoPrefixFile, 6)
	owner := in.AgentNo
	if owner == "" {
		owner = "_"
	}
	key := owner + "/" + no + "/" + name
	if err := s.store.Put(ctx, key, bytes.NewReader(data), int64(len(data)), mt); err != nil {
		return nil, err
	}
	source := in.Source
	if source == "" {
		source = "upload"
	}
	row := entity.File{FileNo: no, AgentNo: in.AgentNo, ConversationNo: in.ConversationNo, RunNo: in.RunNo,
		Source: source, Name: name, MimeType: mt, SizeBytes: int64(len(data)), Sha256: hex.EncodeToString(sum[:]),
		ObjectKey: key, CreatedBy: in.CreatedBy, CreatedAt: time.Now()}
	if err := s.files.Create(ctx, &row); err != nil {
		return nil, err
	}
	out := toFileOut(row)
	return &out, nil
}

func (s *FileService) mustGet(ctx context.Context, no string) (*entity.File, error) {
	f, err := s.files.GetByNo(ctx, no)
	if err != nil {
		return nil, err
	}
	if f == nil {
		return nil, ErrNotFound("文件 %s 不存在", no)
	}
	return f, nil
}

func (s *FileService) Get(ctx context.Context, no string) (*FileOut, error) {
	f, err := s.mustGet(ctx, no)
	if err != nil {
		return nil, err
	}
	out := toFileOut(*f)
	return &out, nil
}

func (s *FileService) List(ctx context.Context, agentNo, conversationNo string) ([]FileOut, error) {
	rows, err := s.files.List(ctx, agentNo, conversationNo, 200)
	if err != nil {
		return nil, err
	}
	out := make([]FileOut, 0, len(rows))
	for _, r := range rows {
		out = append(out, toFileOut(r))
	}
	return out, nil
}

// Delete 删文件：先删对象再删行（对象删失败就不删行，避免留下找不到正文的记录）。
func (s *FileService) Delete(ctx context.Context, no string) error {
	f, err := s.mustGet(ctx, no)
	if err != nil {
		return err
	}
	if err := s.store.Remove(ctx, f.ObjectKey); err != nil {
		return err
	}
	return s.files.DeleteByNo(ctx, no)
}

// DownloadURL 浏览器下载用的预签名地址（另存为原文件名）。
func (s *FileService) DownloadURL(ctx context.Context, no string) (string, error) {
	f, err := s.mustGet(ctx, no)
	if err != nil {
		return "", err
	}
	return s.store.PresignGet(ctx, f.ObjectKey, f.Name, fileURLTTL)
}

// Attachment 下发给 worker 的附件描述：worker 取图用 URL，转给沙箱工具用 SandboxURL。
type Attachment struct {
	FileNo     string `json:"fileNo"`
	Name       string `json:"name"`
	MimeType   string `json:"mimeType"`
	SizeBytes  int64  `json:"sizeBytes"`
	Source     string `json:"source"`
	URL        string `json:"url"`
	SandboxURL string `json:"sandboxUrl"`
}

// Attachments 按编号解析附件并签发地址。只认属于该智能体的文件和平台公共文件（文件页上传、
// 不属于任何智能体）——别的智能体的文件编号塞进请求也拿不到地址。不存在 / 不属于的编号原样
// 返回给调用方报错。
func (s *FileService) Attachments(ctx context.Context, agentNo string, nos []string) ([]Attachment, []string, error) {
	rows, err := s.files.ListByNos(ctx, nos)
	if err != nil {
		return nil, nil, err
	}
	byNo := make(map[string]entity.File, len(rows))
	for _, r := range rows {
		if r.AgentNo == agentNo || r.AgentNo == "" {
			byNo[r.FileNo] = r
		}
	}
	out := make([]Attachment, 0, len(nos))
	var missing []string
	for _, no := range nos {
		f, ok := byNo[no]
		if !ok {
			missing = append(missing, no)
			continue
		}
		u, err := s.store.PresignGet(ctx, f.ObjectKey, "", fileURLTTL)
		if err != nil {
			return nil, nil, err
		}
		su, err := s.store.PresignSandboxGet(ctx, f.ObjectKey, fileURLTTL)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, Attachment{FileNo: f.FileNo, Name: f.Name, MimeType: f.MimeType, SizeBytes: f.SizeBytes,
			Source: f.Source, URL: u, SandboxURL: su})
	}
	return out, missing, nil
}
