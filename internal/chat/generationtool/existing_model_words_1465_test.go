package generationtool_test

import "testing"

// #1465: something made for a model that exists is no new model, so a paid step
// on another model asks; a new model, and a thing whose name has a step's word
// in it, does not.
func TestSomethingMadeForAnExistingModelIsNoNewModel(t *testing.T) {
	for asks, texts := range map[bool][]string{
		true: {
			"给它做一个 LOD 再绑骨", "给它做一个尾巴再绑骨", "给它做一条尾巴再绑骨", "给它再做一个尾巴并绑骨",
			"给这个模型做一个底座再拆分", "给这个角色再做一个披风然后绑骨", "给这只猫做一条尾巴再绑骨", "给 @model1 做一个尾巴再绑骨",
			"给@model1做个底座再拆分", "在它头上做一个帽子再绑骨", "给它的头上再做一个帽子然后绑骨", "先看看，给它做一个尾巴再绑骨",
			"给这个动作人偶再做一个底座然后拆分", "给它做个挥手的动作", "给它做一个动作人偶的贴图",
			"make a tail for it and rig it", "make a stand for this model, then split it", "make a cape for @model1 and rig it",
			"for this model make a tail and rig it", "Make a hat for this cat and rig it",
		},
		false: {
			"做一条龙并绑骨", "做一把椅子，再分割成部件", "做一个动作人偶再绑骨", "做一个会发光的动作人偶并绑骨", "做一个动画角色再绑骨",
			"给我做一个机器人再绑骨", "给我的游戏做一个机器人再绑骨", "给这个游戏做一个机器人再绑骨", "给这个场景做一把椅子再拆分",
			"给它换贴图，再做一把椅子并拆分", "给它换贴图再做一把椅子并拆分", "给它绑骨然后做一个机器人并绑骨", "给它做一个新模型再绑骨",
			"给它做一个尾巴，再做一把椅子并拆分",
			"make a robot for this game and rig it", "make a chair, then split it for it", "make a robot and rig it",
			"make a skeleton warrior and rig it", "make a hat for it and make a chair and split it", "make a robot for items and rig it",
		},
	} {
		for _, text := range texts {
			h := twoRodins(t)
			result, _ := h.runInReply("owner-a", "session-a", "process_model", secondArguments, firstRodinHistory(text), madeSecond(), firstSelected)
			if result.NoSubmission != asks || (len(h.gateway.frozen) == 0) != asks ||
				asks && h.content(result)["source_confirmation_required"] != true {
				t.Errorf("%q: asks = %v, want %v", text, result.NoSubmission, asks)
			}
		}
	}
}
