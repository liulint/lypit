package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Explicit, single-shot text inference. This does not save configuration or
// certify image/video/music capability, and never retries a failed submission.
func (s *Studio) testVendor(c *gin.Context) {
	var input struct {
		Vendor Vendor `json:"vendor"`
		Model  string `json:"model"`
		APIKey string `json:"api_key"`
	}
	if !bind(c, &input) {
		return
	}
	if !s.vendorTestMu.TryLock() {
		result(c, nil, errors.New("已有厂商测试正在执行，请等待结果"))
		return
	}
	defer s.vendorTestMu.Unlock()
	v, ep, secret, err := s.resolveVendorDraft(input.Vendor, input.APIKey)
	if err != nil {
		result(c, nil, err)
		return
	}
	model := strings.TrimSpace(input.Model)
	if !supports(v, "text") || !modelAllows(v, model, "text") {
		result(c, nil, errors.New("此厂商或模型不支持 hello 文本测试；媒体能力请在制作报价后验证"))
		return
	}
	if len(model) > 300 || strings.ContainsAny(model, "\r\n\x00") || (v.Type == "api" && model == "") {
		result(c, nil, errors.New("请填写可用的文本模型 ID"))
		return
	}
	ep.Model = model
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	start := time.Now()
	var reply string
	var diagnostic *CLIHelloDiagnostic
	var cliSecrets []string
	if v.Type == "cli" {
		saved, _ := s.store.settings()
		cliSecrets = s.cliLogSecrets(saved)
		reply, diagnostic, err = helloCLIWithDiagnostics(ctx, ep, cliSecrets)
	} else {
		reply, err = helloAPI(ctx, ep, secret, http.DefaultTransport)
	}
	if err != nil {
		c.JSON(400, gin.H{"error": err.Error(), "diagnostic": diagnostic})
		return
	}
	reply = strings.TrimSpace(reply)
	if v.Type == "cli" {
		reply = sanitizeCLIOutput([]byte(reply), cliSecrets, false)
	}
	if secret != "" {
		reply = strings.ReplaceAll(reply, secret, "[REDACTED]")
	}
	if reply == "" {
		c.JSON(400, gin.H{"error": "接口未返回文本，无法确认测试通过；不会自动重试", "diagnostic": diagnostic})
		return
	}
	if runes := []rune(reply); len(runes) > 300 {
		reply = string(runes[:300]) + "…"
	}
	c.JSON(200, gin.H{"reply": reply, "diagnostic": diagnostic, "elapsed_ms": time.Since(start).Milliseconds(), "message": "hello 文本调用成功，仅验证当前厂商与文本模型；不代表媒体生成能力已通过。"})
}

func helloAPI(ctx context.Context, ep Endpoint, secret string, transport http.RoundTripper) (string, error) {
	body := jsonBytes(map[string]any{"model": ep.Model, "messages": []map[string]string{{"role": "user", "content": "hello"}}, "stream": false})
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(ep.Base, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", errors.New("测试接口地址无效")
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", errors.New("hello 测试已达 60 秒时限，结果未知；请检查网络与代理，不会自动重试")
		}
		return "", errors.New("hello 测试连接失败或已停止，请检查网络、代理与 TLS 证书；结果未知，不会自动重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		hint := "请检查厂商服务状态与接口协议"
		switch resp.StatusCode {
		case 401:
			hint = "认证失败，请检查 API Key 是否正确、是否已失效"
		case 403:
			hint = "访问被拒绝，请检查模型权限及账户或区域限制"
		case 404:
			hint = "接口或模型不存在，请核对 API 根地址与完整模型 ID"
		case 429:
			hint = "请求限流或额度不足，请检查账户用量及并发限制"
		}
		return "", fmt.Errorf("hello 测试返回 HTTP %d，%s；不会自动重试", resp.StatusCode, hint)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, (512<<10)+1))
	if err != nil || len(b) > 512<<10 {
		return "", errors.New("hello 响应过大或不完整；不会自动重试")
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(b, &out) != nil || len(out.Choices) == 0 {
		return "", errors.New("hello 响应格式无效，接口可能与当前文本协议不一致；不会自动重试")
	}
	return out.Choices[0].Message.Content, nil
}

func helloCLI(ctx context.Context, ep Endpoint) (string, error) {
	reply, _, err := helloCLIWithDiagnostics(ctx, ep, nil)
	return reply, err
}

func helloCLIWithDiagnostics(ctx context.Context, ep Endpoint, secrets []string) (string, *CLIHelloDiagnostic, error) {
	start := time.Now()
	d := &CLIHelloDiagnostic{Model: ep.Model, ExitCode: -1}
	path, err := cliExecutable(ep)
	if err != nil {
		return "", d, err
	}
	d.Executable = path
	dir, err := os.MkdirTemp("", "lypit-hello-")
	if err != nil {
		return "", d, err
	}
	output := filepath.Join(dir, "final.txt")
	defer func() { _ = os.Remove(dir) }()
	defer os.Remove(output)
	defer os.Remove(filepath.Join(dir, "final.txt.tmp"))
	cmd, err := newCLICommand(ctx, path, ep.CLI, cliArgs(ep, dir, output)...)
	if err != nil {
		return "", d, err
	}
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader("hello\nReply briefly. Do not read files or use tools.")
	stdout, stderr := &cliLogTail{}, &cliLogTail{}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	configureProcess(cmd)
	cmd.WaitDelay = 3 * time.Second
	runErr := cmd.Run()
	d.ElapsedMS = time.Since(start).Milliseconds()
	if cmd.ProcessState != nil {
		d.ExitCode = cmd.ProcessState.ExitCode()
	}
	d.Stdout = sanitizeCLIOutput(stdout.data, secrets, stdout.total > len(stdout.data))
	d.Stderr = sanitizeCLIOutput(stderr.data, secrets, stderr.total > len(stderr.data))
	d.Truncated = stdout.total > len(stdout.data) || stderr.total > len(stderr.data)
	if runErr != nil {
		d.ExecutionError = sanitizeCLIOutput([]byte(runErr.Error()), secrets, false)
		d.Category, d.Message = classifyCLIHello(ctx, d.Stdout+"\n"+d.Stderr)
		return "", d, errors.New(d.Message + "；不会自动重试。展开诊断查看具体输出")
	}
	if ep.CLI == "codex" {
		b, err := readCLIFile(output)
		return string(b), d, err
	}
	var out struct {
		Result string `json:"result"`
		Error  bool   `json:"is_error"`
	}
	if json.Unmarshal(stdout.data, &out) != nil || out.Error {
		d.Category, d.Message = classifyCLIHello(ctx, d.Stdout+"\n"+d.Stderr)
		return "", d, errors.New(d.Message + "；CLI hello 未返回成功结果，不会自动重试")
	}
	return out.Result, d, nil
}
