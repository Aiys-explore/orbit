package update

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Activity is the live Orbit work that should block an in-place upgrade.
type Activity struct {
	PendingApprovals   int `json:"pendingApprovals"`
	InFlightDeliveries int `json:"inFlightDeliveries"`
	ActiveTasks        int `json:"activeTasks"`
}

// Blocked reports whether any guarded activity is present.
func (a Activity) Blocked() bool {
	return a.PendingApprovals > 0 || a.InFlightDeliveries > 0 || a.ActiveTasks > 0
}

// Reasons returns human-readable blockers.
func (a Activity) Reasons() []string {
	var out []string
	if a.PendingApprovals > 0 {
		out = append(out, fmt.Sprintf("%d 条待审批", a.PendingApprovals))
	}
	if a.InFlightDeliveries > 0 {
		out = append(out, fmt.Sprintf("%d 条进行中的消息投递", a.InFlightDeliveries))
	}
	if a.ActiveTasks > 0 {
		out = append(out, fmt.Sprintf("%d 个运行中的任务", a.ActiveTasks))
	}
	return out
}

// CheckSafe returns an error when activity is present and force is false.
func CheckSafe(act Activity, force bool) error {
	if force || !act.Blocked() {
		return nil
	}
	return fmt.Errorf("当前仍有%s，已取消更新（可用 --force 强制升级）", strings.Join(act.Reasons(), "、"))
}

type persistedState struct {
	Messages []struct {
		Status string `json:"status"`
	} `json:"messages"`
}

type persistedTasksFile struct {
	Tasks []struct {
		State string `json:"state"`
	} `json:"tasks"`
}

// InspectDisk reads persisted messages and tasks. Pending approvals live only
// in the running daemon, so they are counted as zero when Orbit is stopped.
func InspectDisk(statePath, tasksPath string) Activity {
	var act Activity
	if data, err := os.ReadFile(statePath); err == nil {
		var st persistedState
		if json.Unmarshal(data, &st) == nil {
			for _, m := range st.Messages {
				if m.Status == "queued" || m.Status == "delivering" {
					act.InFlightDeliveries++
				}
			}
		}
	}
	if data, err := os.ReadFile(tasksPath); err == nil {
		var tf persistedTasksFile
		if json.Unmarshal(data, &tf) == nil {
			for _, task := range tf.Tasks {
				if task.State == "queued" || task.State == "running" {
					act.ActiveTasks++
				}
			}
		}
	}
	return act
}

// CountMessages counts queued or delivering messages.
func CountMessages(statuses []string) int {
	n := 0
	for _, s := range statuses {
		if s == "queued" || s == "delivering" {
			n++
		}
	}
	return n
}

// CountTasks counts queued or running tasks.
func CountTasks(states []string) int {
	n := 0
	for _, s := range states {
		if s == "queued" || s == "running" {
			n++
		}
	}
	return n
}
