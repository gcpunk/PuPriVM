package rustcli

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

const (
	ExecuteSP1OnlyCommand = "exerssp1only"
	VerifySP1OnlyCommand  = "vrfrssp1only"
)

// commandResponse 是外部 Rust 工具返回的统一状态格式。
type commandResponse struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// RunStatus 执行外部命令，并要求其返回 JSON success 状态。
func RunStatus(command string, args ...string) error {
	cmd := exec.Command(command, args...)
	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && len(exitErr.Stderr) > 0 {
			return fmt.Errorf("run %s: %w (stderr: %s)", command, err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return fmt.Errorf("run %s: %w", command, err)
	}

	var response commandResponse
	if err := json.Unmarshal(output, &response); err != nil {
		return fmt.Errorf("decode %s response: %w", command, err)
	}
	if response.Status != "success" {
		return fmt.Errorf("%s returned status %q: %s", command, response.Status, response.Message)
	}
	return nil
}
