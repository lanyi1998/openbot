package bots

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"syscall"

	"project/internal/llm"

	"github.com/containerd/errdefs"
	"gorm.io/gorm"
)

type Failure struct {
	Stage  string
	Detail string
}

type diagnosticError struct {
	Failure
	cause error
}

func (e *diagnosticError) Error() string { return e.Detail }
func (e *diagnosticError) Unwrap() error { return e.cause }

func stageError(stage, detail string, cause error) error {
	return &diagnosticError{Failure: Failure{Stage: stage, Detail: detail}, cause: cause}
}

// Only diagnostic messages constructed by the control service are persisted.
// Untrusted provider responses, request contents, and credentials stay out of logs.
func describeFailure(stage string, err error) Failure {
	var diagnosed *diagnosticError
	if errors.As(err, &diagnosed) {
		return diagnosed.Failure
	}
	var dns *net.DNSError
	var network net.Error
	detail := "Operation did not complete"
	switch {
	case err == nil:
	case errors.Is(err, llm.ErrUnavailable):
		detail = err.Error()
	case errors.Is(err, context.DeadlineExceeded), errdefs.IsDeadlineExceeded(err):
		detail = "Operation timed out"
	case errors.Is(err, context.Canceled):
		detail = "Operation was interrupted"
	case errors.Is(err, ErrContextBudget):
		detail = "Conversation exceeds the configured model context budget"
	case errors.Is(err, ErrUnauthorized), errdefs.IsUnauthorized(err):
		detail = "Authentication was rejected"
	case errors.Is(err, os.ErrPermission), errdefs.IsPermissionDenied(err):
		detail = "Permission denied"
	case errors.Is(err, gorm.ErrRecordNotFound), errors.Is(err, os.ErrNotExist), errdefs.IsNotFound(err):
		detail = "Required resource was not found"
	case errors.Is(err, ErrInvalid), errdefs.IsInvalidArgument(err):
		detail = "Invalid request or configuration"
	case errors.Is(err, ErrConflict), errdefs.IsConflict(err):
		detail = "Resource is busy or in an unexpected state"
	case errors.Is(err, syscall.ECONNREFUSED):
		detail = "Connection refused"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		detail = "Connection closed before the response completed"
	case errors.As(err, &dns):
		detail = "DNS lookup failed"
	case errors.As(err, &network) && network.Timeout():
		detail = "Network request timed out"
	case errdefs.IsUnavailable(err):
		detail = "Service unavailable"
	case errdefs.IsResourceExhausted(err):
		detail = "Resource limit exhausted"
	case errdefs.IsFailedPrecondition(err):
		detail = "Required resource is not ready"
	case errdefs.IsInternal(err):
		detail = "Service returned an internal error"
	default:
		detail = fmt.Sprintf("Unexpected error (%T)", err)
	}
	return Failure{Stage: stage, Detail: detail}
}

func operationError(stage, operation string, err error) error {
	return stageError(stage, operation+": "+describeFailure(stage, err).Detail, err)
}

type RuntimeCheck struct {
	Name    string
	Ready   bool
	Pending bool
	Detail  string
}

func (s *Scheduler) RuntimeChecks(ctx context.Context) []RuntimeCheck {
	s.mu.Lock()
	scheduler := RuntimeCheck{Name: "Scheduler", Ready: s.recoveryComplete && !s.recoveryRequired && s.schedulerIssue == "", Detail: s.schedulerIssue}
	s.mu.Unlock()
	if scheduler.Detail == "" {
		if scheduler.Ready {
			scheduler.Detail = "Ready to dispatch runs"
		} else {
			scheduler.Detail = "Waiting for Docker recovery"
		}
	}
	if runtime, ok := s.Runtime.(*DockerRuntime); ok && runtime.ImageBuildRoot != "" && scheduler.Ready {
		image := runtime.runtimeImageStatus()
		if !image.Ready {
			scheduler.Ready = false
			scheduler.Pending = image.Pending
			scheduler.Detail = "Waiting for runtime image"
		}
	}
	checks := []RuntimeCheck{scheduler}
	if runtime, ok := s.Runtime.(interface {
		Checks(context.Context) []RuntimeCheck
	}); ok {
		checks = append(checks, runtime.Checks(ctx)...)
	}
	return checks
}

// friendlyFailureMessage maps internal diagnostics to a user-safe Chinese message with the Run ID.
func friendlyFailureMessage(runID, stage, fallback string, cause error, failure Failure) string {
	reason := friendlyFailureReason(stage, fallback, cause, failure)
	if runID == "" {
		return reason
	}
	return fmt.Sprintf("%s（Run ID：%s）", reason, runID)
}

func friendlyFailureReason(stage, fallback string, cause error, failure Failure) string {
	detail := strings.ToLower(failure.Detail)
	lowerStage := strings.ToLower(stage)
	switch {
	case errors.Is(cause, ErrContextBudget):
		return "对话内容超出模型上下文窗口，请缩短对话后重试"
	case errors.Is(cause, context.DeadlineExceeded) || strings.Contains(detail, "timed out") || strings.Contains(detail, "timeout"):
		return "执行超时，请稍后重试"
	case errors.Is(cause, context.Canceled):
		return "执行已取消"
	}
	modelRelated := errors.Is(cause, llm.ErrUnavailable) ||
		strings.Contains(lowerStage, "model") || strings.Contains(lowerStage, "conversation context") || lowerStage == "group turn" || lowerStage == "group execution"
	if modelRelated {
		switch {
		case strings.Contains(detail, "http 401"), strings.Contains(detail, "http 403"), strings.Contains(detail, "api key was rejected"), strings.Contains(detail, "authentication"):
			return "模型服务认证失败，请联系管理员检查模型密钥"
		case strings.Contains(detail, "http 429"):
			return "模型请求过于频繁，请稍后重试"
		case strings.Contains(detail, "http 400"):
			return "模型请求参数异常，请联系管理员检查模型配置"
		case strings.Contains(detail, "http 5"):
			return "模型服务暂时不可用，请稍后重试"
		case strings.Contains(detail, "dns"), strings.Contains(detail, "could not be resolved"):
			return "无法解析模型服务地址，请联系管理员检查接口地址"
		case strings.Contains(detail, "refused the connection"), strings.Contains(detail, "unable to reach"):
			return "无法连接到模型服务，请稍后重试"
		case strings.Contains(detail, "empty response"):
			return "模型返回了空响应，请稍后重试"
		case strings.Contains(detail, "not configured"), strings.Contains(detail, "missing"), strings.Contains(detail, "unavailable"), strings.Contains(detail, "incomplete"), strings.Contains(detail, "configuration"):
			return "模型服务尚未配置或暂不可用，请联系管理员"
		case strings.Contains(detail, "interrupted"), strings.Contains(detail, "stream"), strings.Contains(detail, "connection closed"):
			return "模型响应中断，请稍后重试"
		default:
			return "模型请求失败，请稍后重试"
		}
	}
	switch {
	case strings.Contains(lowerStage, "runtime"), strings.Contains(lowerStage, "docker"), strings.Contains(detail, "container"), strings.Contains(detail, "docker"):
		return "Bot 运行环境异常，请稍后重试"
	case strings.Contains(lowerStage, "attachment"):
		return "附件处理失败，请检查文件后重试"
	case strings.Contains(detail, "permission"), strings.Contains(detail, "authentication"), strings.Contains(detail, "unauthorized"):
		return "权限不足或凭据无效，请稍后重试"
	case strings.Contains(detail, "not found"), strings.Contains(detail, "not exist"):
		return "执行所需资源不存在，请稍后重试"
	case strings.Contains(detail, "conflict"), strings.Contains(detail, "busy"):
		return "资源正在忙碌，请稍后重试"
	default:
		if strings.TrimSpace(fallback) != "" && containsChinese(fallback) {
			return fallback
		}
		return "Bot 执行失败，请稍后重试"
	}
}

func containsChinese(value string) bool {
	for _, r := range value {
		if r >= 0x4e00 && r <= 0x9fff {
			return true
		}
	}
	return false
}
