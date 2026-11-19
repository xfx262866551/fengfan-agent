package service

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// DocReaderFileParser 把上游 docreader 客户端适配为临时文件解析端口
// （A20 生产接线；文件类型约定与知识导入一致：小写扩展名不带点）。
// reader 为 nil（未配置 DOCREADER_ADDR 的离线部署）时解析失败，
// 由调用方把文件标记为 parse_failed —— 问答主流程不受影响。
type DocReaderFileParser struct {
	reader interfaces.DocReader
}

// NewDocReaderFileParser constructs the adapter.
func NewDocReaderFileParser(reader interfaces.DocReader) *DocReaderFileParser {
	return &DocReaderFileParser{reader: reader}
}

// ParseText parses one uploaded file into markdown text via docreader.
func (p *DocReaderFileParser) ParseText(
	ctx context.Context, fileName string, rawBytes []byte,
) (string, error) {
	if p == nil || p.reader == nil {
		return "", errors.New("ephemeral_files: docreader not configured")
	}
	fileType := strings.ToLower(strings.TrimPrefix(filepath.Ext(fileName), "."))
	res, err := p.reader.Read(ctx, &types.ReadRequest{
		FileContent: rawBytes,
		FileName:    fileName,
		FileType:    fileType,
		Title:       fileName,
	})
	if err != nil {
		return "", err
	}
	if res == nil {
		return "", errors.New("ephemeral_files: empty docreader result")
	}
	if res.Error != "" {
		return "", errors.New(res.Error)
	}
	return res.MarkdownContent, nil
}
