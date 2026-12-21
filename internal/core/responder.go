package core

import "time"

// EvaluateAutoResponse 依据当前路由策略决定新条目是否立即生成自动回执。
// 设计约束：
// 1. 仅当生效模式为 auto 时才会自动回复；manual 与 supervisor 均保持 pending。
// 2. 若条目显式声明 RequireHuman=true（安全逃生舱），即便处于 auto 模式也强制停留 pending 等待真人。
func EvaluateAutoResponse(item *Item, mode ModeConfig, now time.Time) *Feedback {
	if item == nil || item.RequireHuman {
		return nil
	}
	if mode.EffectiveMode(item.Project) != ModeAuto {
		return nil
	}

	reply := mode.AutoReply
	if reply == "" {
		reply = DefaultModeConfig().AutoReply
	}

	fb := &Feedback{
		AnsweredBy: "auto-rule",
		DecidedAt:  now.UTC(),
	}

	if item.Kind == KindAsk {
		fb.Decision = StatusAnswered
		if mode.AutoPickRecommended && item.Ask != nil {
			questions := item.Ask.EffectiveQuestions(item.Title)
			if len(questions) > 1 {
				answers := make(map[string]QuestionAnswer, len(questions))
				var firstPicked []string
				anyPicked := false
				for i, q := range questions {
					var picked []string
					for _, opt := range q.Options {
						if opt.Recommended {
							picked = append(picked, opt.Key)
							if !q.MultiSelect {
								break
							}
						}
					}
					if len(picked) > 0 {
						anyPicked = true
						answers[q.ID] = QuestionAnswer{Selected: picked}
						if i == 0 {
							firstPicked = picked
						}
					}
				}
				if anyPicked {
					fb.SelectedOptions = firstPicked
					fb.Answers = answers
					return fb
				}
			}
			var picked []string
			for _, opt := range item.Ask.Options {
				if opt.Recommended {
					picked = append(picked, opt.Key)
					if !item.Ask.MultiSelect {
						break
					}
				}
			}
			if len(picked) > 0 {
				fb.SelectedOptions = picked
				return fb
			}
		}
		fb.Comment = reply
		return fb
	}

	// 单展示或 2..N 对比条目在 auto 模式下自动放行，若存在候选默认记录首位以便下游继续。
	fb.Decision = StatusApproved
	if len(item.Candidates) > 0 {
		fb.Winner = item.Candidates[0].ID
	}
	fb.Comment = reply
	return fb
}
