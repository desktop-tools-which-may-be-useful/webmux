package hybrid

import (
	"fmt"

	"github.com/rainchan/webmux/internal/session"
)

// ChoiceInterrupt answers a switch paused in PhaseAwaitingTurnChoice: write
// the profile's interrupt key anyway. force skips the interrupt and cancel
// keeps the terminal side.
const ChoiceInterrupt = "interrupt"

// turnUncertain reports a wait whose turn state the terminal signals cannot
// decide: the session waits without an attention, so it is either an idle base
// prompt or an in-turn terminal read. Interrupting the second one can destroy
// work, so a switch asks the user before writing an interrupt key.
func turnUncertain(info session.Info) bool {
	return info.Status == session.StatusWaiting && info.Attention == nil
}

// checkChoice reports whether choice is valid while phase waits for an answer.
// Wait answers an interrupt timeout; interrupt answers an unknown turn state;
// force and cancel answer either.
func checkChoice(phase Phase, choice string) error {
	switch {
	case phase == PhaseAwaitingTurnChoice && choice == ChoiceWait:
		return fmt.Errorf("%w: wait 只用于中断超时", ErrConflict)
	case phase == PhaseAwaitingChoice && choice == ChoiceInterrupt:
		return fmt.Errorf("%w: interrupt 只用于未知回合状态", ErrConflict)
	case phase == PhaseAwaitingTurnChoice || phase == PhaseAwaitingChoice:
		return nil
	default:
		return fmt.Errorf("%w: 没有等待选择的切换", ErrConflict)
	}
}

// runUnknownToACP waits for the explicit turn-state choice. It deliberately
// does not poll terminal idleness: only the user's answer resolves ambiguity.
func (a *actor) runUnknownToACP(op *switchOp, t target, choice <-chan string) {
	var selected string
	select {
	case selected = <-choice:
	case <-a.quit:
		return
	}
	switch selected {
	case ChoiceCancel:
		a.sync(func() { a.switchCancelled(op) })
	case ChoiceInterrupt:
		a.runToACP(op, t, true)
	case ChoiceForce:
		a.runToACP(op, t, false)
	}
}
