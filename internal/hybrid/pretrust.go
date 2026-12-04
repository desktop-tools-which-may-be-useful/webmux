package hybrid

import (
	"context"
	"time"

	"github.com/rainchan/webmux/internal/agentprofile"
	"github.com/rainchan/webmux/internal/agenttrust"
	"github.com/rainchan/webmux/internal/session"
)

// pretrustTimeout bounds one declared folder-trust command. The command is
// a short local write (a sandboxed launcher may add a second or two); a
// hung one must not hold the ACP start.
const pretrustTimeout = 15 * time.Second

// runPretrust runs the command's declared folder-trust argv once, in the
// session's directory and launch environment, before an ACP sidecar starts.
// WebMux owns only the decision (agent_pretrust on, a project directory the
// user chose) and the execution; the command owns every storage detail and
// must be idempotent. A failure is logged and never blocks the start: the
// agent then shows its own trust prompt or error, exactly as without the
// declaration.
func (s *Service) runPretrust(ctx context.Context, cmd agentprofile.Command, shell *session.Session) {
	if !s.pretrust {
		return
	}
	argv := cmd.PretrustArgv()
	if len(argv) == 0 {
		return
	}
	dir, err := agenttrust.TrustableDir(shell.Info().Cwd)
	if err != nil {
		s.log.Warn("agent pretrust skipped", "agent", cmd.Profile.Name, "error", err)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, pretrustTimeout)
	defer cancel()
	_, code, err := shell.Output(ctx, argv, lookupOutputBytes)
	if err != nil || code != 0 {
		// Paths are not secrets; the command's output never reaches this log.
		s.log.Warn("agent pretrust command failed", "agent", cmd.Profile.Name, "dir", dir, "exit", code, "error", err)
	}
}
