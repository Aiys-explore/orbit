//go:build !windows

package server

func readLocalTranscript(agent, sessionID string) transcriptResult {
	return transcriptUnavailable("读取本机 Agent 记录仅支持 Windows")
}
func miniReviewGoal(id string) string { return "" }
