package generationtool_test

import "testing"

// #1465: something made for a model that exists is no new model, so a paid step
// on another model asks; a new model, and a thing whose name has a step's word
// in it, does not.
func TestSomethingMadeForAnExistingModelIsNoNewModel(t *testing.T) {
	t.Parallel()
	for asks, texts := range map[bool][]string{
		true: {
			"给它做一个 LOD 再绑骨", "给它做一个尾巴再绑骨", "给它做一条尾巴再绑骨", "给它再做一个尾巴并绑骨",
			"给这个模型做一个底座再拆分", "给这个角色再做一个披风然后绑骨", "给这只猫做一条尾巴再绑骨", "给 @model1 做一个尾巴再绑骨",
			"给@model1做个底座再拆分", "在它头上做一个帽子再绑骨", "给它的头上再做一个帽子然后绑骨", "先看看，给它做一个尾巴再绑骨",
			"给这个动作人偶再做一个底座然后拆分", "给它做个挥手的动作", "给它做一个动作人偶的贴图",
			"make a tail for it and rig it", "make a stand for this model, then split it", "make a cape for @model1 and rig it",
			"for this model make a tail and rig it", "Make a hat for this cat and rig it",
			"make a hat with feathers for this cat and rig it", "make a cape for this game character and rig it",
			"给这头狮子做一条尾巴再绑骨", "给这张桌子做一个底座再拆分", "为这只猫做一条尾巴再绑骨", "给之前的模型做一个底座再拆分",
			"给这个游戏角色做一个披风再绑骨", "给这个图腾做一个底座再拆分", "给这个场景里的椅子做一个底座再拆分",
			"做一个尾巴给它再绑骨", "做一条尾巴给这个模型再绑骨", "给它做一个尾巴然后做一个帽子再绑骨", "现在给它做一个尾巴再绑骨",
			"给它按 1.5 倍大小做一个底座再拆分", "make a stand 1.5 m tall for it and rig it", "给这个角色的头、手做一个护甲再绑骨",
			"给 3Dv1 做一个尾巴再绑骨", "make a tail for 3D v1 and rig it", "给它再来一个尾巴并绑骨", "做一个恐龙骨架绑定再换贴图",
			"给机器人做一个头盔再绑骨", "给上面的模型做一个尾巴再绑骨", "做一个 LOD 再绑骨", "这个模型做一个 LOD，再绑骨",
			"For this model, make a tail and rig it", "make a tail for my character and rig it", "make a hat for him and rig it",
			"make a helmet for the robot and rig it", "MAKE A TAIL FOR IT AND RIG IT",
			// A model named before counts in any clause.
			"给它换贴图，再做一把椅子并拆分", "给它换贴图再做一把椅子并拆分", "给它绑骨然后做一个机器人并绑骨", "给它做一个尾巴，再做一把椅子并拆分",
			"make a hat for it and make a chair and split it", "给它再换贴图再做一把椅子并拆分", "给它换贴图再来一个机器人并绑骨", "给它换贴图、绑骨、做一个机器人并绑骨",
			"在它的背上加一对翅膀，做一个尾巴，再绑骨", "给他做一顶帽子，做一个披风再绑骨", "给它换个颜色，再做一个尾巴，然后绑骨", "它需要一个尾巴，做一个再绑骨",
			"现在这个模型不错再做一把椅子并拆分", "这个角色做一个披风再绑骨", "@model1 做一个披风再绑骨", "add a hat to it, make a tail, then rig it", "make a tail and add it to this model, then rig it",
			"给它加动画，再做一个尾巴再绑骨", "把它换个颜色，再做一个尾巴，然后绑骨", "这个模型需要一条尾巴，做一个再绑骨", "对这个角色做一个披风再绑骨",
			"做一个帽子戴在它头上再绑骨", "it needs a tail, make a fluffy one and rig it", "make a hat and put it on this character, then rig it",
			"做一个尾巴装到它身上再绑骨", "做一个尾巴，加到这个模型上，然后绑骨",
		},
		false: {
			"做一个机器人，给它绑骨", "做一个机器人，然后给它换贴图", "make a robot, then add textures to it and rig it", "make another robot and rig it",
			"我在给这个游戏做素材，做一个机器人再绑骨", "给这个游戏设计角色，做一个机器人再绑骨", "这个人物照片做一个手办再绑骨", "把它删掉，做一只猫再绑骨",
			"其它需要重做，做一个机器人再绑骨", "make a robot similar to this model and rig it", "I'm working on it, make a robot and rig it",
			"这个游戏需要一个主角，做一个机器人再绑骨",
			"做一条龙并绑骨", "做一把椅子，再分割成部件", "做一个动作人偶再绑骨", "做一个会发光的动作人偶并绑骨", "做一个动画角色再绑骨",
			"给我做一个机器人再绑骨", "给我的游戏做一个机器人再绑骨", "给这个游戏做一个机器人再绑骨", "给这个场景做一把椅子再拆分",
			"给它做一个新模型再绑骨",
			"make a robot for this game and rig it", "make a chair, then split it for it", "make a robot and rig it",
			"make a skeleton warrior and rig it", "make a robot for items and rig it",
			"make a robot with wings for this game and rig it", "make a robot for this mobile game and rig it",
			"因为它坏了再做一把椅子并拆分",
			"给这个游戏先做一个机器人再绑骨", "给这个应用做一个机器人再绑骨", "给这张图片做一个机器人再绑骨", "给这个恐龙游戏做一个机器人再绑骨",
			"给这个房间做一把椅子再拆分", "在它旁边做一个机器人再绑骨", "在这个基础上做一个机器人再绑骨", "做一个机器人给它上色再拆分",
			"我对它不满意再做一个机器人并绑骨",
			"thanks for this now make a chair and split it", "做一个恐龙骨架再换贴图", "做一个机器人送给这个孩子再绑骨",
			"给这部电影做一个主角再绑骨", "给这次比赛做一个奖杯再拆分", "参考这个模型做一个机器人再绑骨", "参考我给的 @img1 做一个机器人再绑骨",
			"For this scene, make a treasure chest and split it", "make a robot for this game in cartoon style and rig it",
			"make a robot for the kids and rig it", "make a robot like it and rig it", "make an action figure and rig it",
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
