package model

import "testing"

const runtimeNoticeSample = "<background-task-finished>\n" +
	"Local background tasks have finished in this conversation.\n" +
	"  <task task_id=\"bg_2a230a43\" status=\"succeeded\" description=\"运行隔离端到端验收\" ended_at_ms=\"1797924403094\"/>\n" +
	"Use task_output with each task_id to read the results, then report the relevant results to the user as a normal assistant reply in this conversation.\n" +
	"Do not mention this internal notice unless it is necessary to explain the results.\n" +
	"</background-task-finished>"

func TestIsRuntimeNoticePrompt(t *testing.T) {
	truncated := "<background-task-finished>\nLocal background tasks have finished in this conversation.\n  <task task_id=\"bg_2a230a43\"…"
	cases := []struct {
		name   string
		prompt string
		want   bool
	}{
		{"exact notice", runtimeNoticeSample, true},
		{"surrounding whitespace", "\r\n  " + runtimeNoticeSample + "\n\n", true},
		{"crlf notice", "<background-task-finished>\r\nLocal background tasks have finished in this conversation.\r\n</background-task-finished>", true},
		{"leading user text then notice", "帮我看一下\n" + runtimeNoticeSample, false},
		{"notice then trailing question", runtimeNoticeSample + "\n还有别的吗？", false},
		{"prose quoting tag", "这个 <background-task-finished> 标签是什么？", false},
		{"tag without runtime sentence", "<background-task-finished><task task_id=\"bg_1\"/></background-task-finished>", false},
		{"truncated preview", truncated, false},
		{"ordinary prompt", "检查一下发布清单", false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		if got := IsRuntimeNoticePrompt(tc.prompt); got != tc.want {
			t.Errorf("%s: IsRuntimeNoticePrompt() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestIsRuntimeNoticeTextAndFragment(t *testing.T) {
	truncated := "<background-task-finished>\nLocal background tasks have finished in this conversation.\n  <task task_id=\"bg_2a230a43\"…"
	textCases := []struct {
		name string
		text string
		want bool
	}{
		{"exact notice", runtimeNoticeSample, true},
		{"surrounding whitespace", "\n " + runtimeNoticeSample + " \n", true},
		{"truncated preview", truncated, true},
		{"uppercase tag truncated", "<BACKGROUND-TASK-FINISHED>\nLocal background tasks have finished in this conversation.…", true},
		{"leading user text then notice", "帮我看一下\n" + runtimeNoticeSample, false},
		{"complete notice then trailing question", runtimeNoticeSample + "\n还有别的吗？", false},
		{"truncated notice plus trailing question", runtimeNoticeSample + "\n还有别的吗…", false},
		{"tag only", "<background-task-finished>", false},
		{"tag without runtime sentence", "<background-task-finished><task task_id=\"bg_1\"/></background-task-finished>", false},
		{"ordinary text", "检查一下发布清单", false},
		{"empty", "", false},
	}
	for _, tc := range textCases {
		if got := IsRuntimeNoticeText(tc.text); got != tc.want {
			t.Errorf("%s: IsRuntimeNoticeText() = %v, want %v", tc.name, got, tc.want)
		}
	}
	fragmentCases := []struct {
		name string
		text string
		want bool
	}{
		{"bare tag", "<background-task-finished>", true},
		{"padded tag", "  <background-task-finished>\n", true},
		{"uppercase tag", "<Background-Task-Finished>", true},
		{"tag with following line", "<background-task-finished>\nLocal background tasks have finished in this conversation.", false},
		{"ordinary prompt", "<background-task-finished> 是什么", false},
		{"empty", "", false},
	}
	for _, tc := range fragmentCases {
		if got := IsRuntimeNoticeFragment(tc.text); got != tc.want {
			t.Errorf("%s: IsRuntimeNoticeFragment() = %v, want %v", tc.name, got, tc.want)
		}
	}
}
