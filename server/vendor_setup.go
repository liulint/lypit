package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/pelletier/go-toml/v2"
)

type CLIHelloDiagnostic struct {
	Executable     string `json:"executable"`
	Model          string `json:"model"`
	ElapsedMS      int64  `json:"elapsed_ms"`
	ExitCode       int    `json:"exit_code"`
	ExecutionError string `json:"execution_error,omitempty"`
	Category       string `json:"category,omitempty"`
	Message        string `json:"message,omitempty"`
	Stdout         string `json:"stdout"`
	Stderr         string `json:"stderr"`
	Truncated      bool   `json:"truncated"`
}

func classifyCLIHello(ctx context.Context, output string) (string, string) {
	x := strings.ToLower(output)
	switch {
	case strings.Contains(x, "knows no model"), strings.Contains(x, "model_not_found"), strings.Contains(x, "model not found"), strings.Contains(x, "model does not exist"):
		return "model_not_found", "模型不存在：请填写此 CLI 或代理提供的完整模型 ID（包括路由前缀），测试模型与服务模型需一致"
	case strings.Contains(x, "401"), strings.Contains(x, "unauthorized"), strings.Contains(x, "not logged in"), strings.Contains(x, "authentication failed"):
		return "authentication", "认证失败：请在此电脑完成 CLI 登录，或检查代理凭据"
	case strings.Contains(x, "403"), strings.Contains(x, "permission denied"):
		return "permission", "访问被拒绝：请检查模型权限或本机可执行文件权限"
	case strings.Contains(x, "429"), strings.Contains(x, "quota"), strings.Contains(x, "rate limit"):
		return "quota", "账户额度不足或请求限流：请检查账户用量及代理限额"
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "timeout", "hello 测试已达 60 秒时限，结果未知；请检查网络、代理和 CLI 重连输出，不要连续重复测试"
	case ctx.Err() != nil:
		return "cancelled", "hello 测试已停止，结果未知"
	case strings.Contains(x, "failed to connect"), strings.Contains(x, "connection refused"), strings.Contains(x, "timed out"), strings.Contains(x, "426 upgrade required"):
		return "connection", "连接失败：请检查 CLI 使用的代理是否运行、地址是否可达；WebSocket 回退信息请见诊断"
	default:
		return "process_exit", "CLI 进程未成功完成，请根据下方输出检查安装版本、参数兼容性或服务响应"
	}
}

// Filesystem metadata only: no CLI execution, login, or network/model request.
func (s *Studio) inspectVendor(c *gin.Context) {
	var input struct {
		Vendor Vendor `json:"vendor"`
	}
	if !bind(c, &input) {
		return
	}
	v := input.Vendor
	if v.Type != "cli" {
		result(c, nil, errors.New("环境检测仅适用于本地 CLI"))
		return
	}
	if v.Executable != "" && (!filepath.IsAbs(v.Executable) || len(v.Executable) > 4096 || strings.ContainsAny(v.Executable, "\r\n\x00")) {
		result(c, nil, errors.New("CLI 路径须为绝对可执行文件路径，不支持命令参数"))
		return
	}
	path, err := cliExecutable(Endpoint{CLI: v.CLI, Executable: v.Executable})
	message := "已找到可执行文件；尚未验证登录和模型权限"
	if err != nil {
		message = err.Error()
	}
	model, note := "", ""
	if v.CLI == "codex" {
		model, note = codexConfiguredModel()
	}
	c.JSON(200, gin.H{"ready": err == nil, "executable": path, "version": cliPackageVersion(path, v.CLI), "message": message, "default_model": model, "config_note": note, "catalog": localCLIModels(v)})
}

// Official npm package metadata is safe to inspect without starting the CLI.
// Native installations may have no package metadata; do not guess their version.
func cliPackageVersion(path, adapter string) string {
	if path == "" {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		path = resolved
	}
	pkg := "@openai/codex"
	if adapter == "claude" {
		pkg = "@anthropic-ai/claude-code"
	}
	for _, file := range []string{
		filepath.Join(filepath.Dir(path), "..", "package.json"),
		filepath.Join(filepath.Dir(path), "package.json"),
		filepath.Join(filepath.Dir(path), "node_modules", filepath.FromSlash(pkg), "package.json"),
	} {
		f, err := os.Open(file)
		if err != nil {
			continue
		}
		info, statErr := f.Stat()
		var b []byte
		if statErr == nil && info.Mode().IsRegular() && info.Size() <= 64<<10 {
			b, _ = io.ReadAll(io.LimitReader(f, (64<<10)+1))
		}
		f.Close()
		var meta struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}
		if len(b) <= 64<<10 && json.Unmarshal(b, &meta) == nil && meta.Name == pkg && len(meta.Version) < 100 && !strings.ContainsAny(meta.Version, "\r\n\x00") {
			return meta.Version
		}
	}
	return ""
}

// Only expose the model field. Never return auth, provider credentials or raw TOML.
func codexConfiguredModel() (string, string) {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		user, _ := os.UserHomeDir()
		home = filepath.Join(user, ".codex")
	}
	f, err := os.Open(filepath.Join(home, "config.toml"))
	if err != nil {
		return "", "未读取到用户默认模型；可手动填写完整模型 ID"
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return "", "配置文件过大或无效，请手动填写模型 ID"
	}
	b, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	var cfg struct {
		Model   string `toml:"model"`
		Profile string `toml:"profile"`
	}
	if err != nil || len(b) > 1<<20 || toml.Unmarshal(b, &cfg) != nil {
		return "", "无法解析用户配置，请手动填写模型 ID"
	}
	if cfg.Profile != "" {
		return "", "CLI 配置启用了 profile；请明确填写实际模型 ID，避免继承隐藏配置"
	}
	if len(cfg.Model) > 300 || strings.ContainsAny(cfg.Model, "\r\n\x00") {
		return "", "用户默认模型格式无效"
	}
	return cfg.Model, "来自用户 config.toml，仅作提示；环境变量及 CLI 配置覆盖仍可能影响实际执行"
}
