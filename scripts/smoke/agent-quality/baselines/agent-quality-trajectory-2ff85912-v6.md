# Agent 产出质量评测（trajectory-fake）

- revision: `2ff85912d80ffd951cd5d2df9909f844507a7b7f` (dirty)
- 请求集: version 6, sha256 `1535e9cabd5b67e331a3c2f91eee7da07d7ab9947db54c62a5eb6c270dc0d014`
- 上游形态: `fake`；可比指标: （无）
- **不可比指标: chat 指标（回合、工具调用、打断、返工、检查点）；产物指标（output 的 2D 尺寸/背景/主体覆盖、3D 面数/拓扑/UV/贴图/缩放，以及 output:* 检查）**
- 可比性: 上游形态 fake：生成侧与 chat 侧都不是真实上游，产物是占位物，chat 与产物指标都不能与 live/mixed 运行比较（只能与同形态的轨迹运行比较）
- **无法与基线对比：baselines/下没有 mode=trajectory-fake、请求集 v6 的 agent-quality 报告（现有：mode trajectory-fake 请求集 v2、mode trajectory-fake 请求集 v3、mode trajectory-fake 请求集 v4）；没有可比基线，本次结果不能说明是否有回退**
- 用例: 16；硬失败: 0；成功率: 100.0%
- 仅记录（不参与通过判定）: 48 项；已跳过（不参与通过判定）: 0 项
- 合计: 工具调用 70，付费调用 35，打断 19，inspect 8，render 6，对照 1，自检记录 1，计费 {'meshy.credit': '368'}
- 交互形态（#407）: Agent 轮数 73，文本反问 0，被拒绝的工具调用 0 {}
- 返工: 1（修订 1）；检查点 1（失败 1，放弃 0，无法判断 0）

| 用例 | 结果 | 工具 | 付费 | 打断 | 轮数 | 反问 | 拒绝 | inspect | render | 对照 | 自检 | 返工 | 修订 | 检查点 | 耗时 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 3d-humanoid-character | PASS | 5 | 1 | 2 | 6 | 0 | 0 | 1 | 1 | 0 | 0 | 0 | 0 | 0 | 8.2s |
| 3d-hard-surface-prop | PASS | 5 | 1 | 2 | 6 | 0 | 0 | 1 | 1 | 0 | 0 | 0 | 0 | 0 | 8.9s |
| 3d-scene-piece | PASS | 5 | 1 | 2 | 6 | 0 | 0 | 1 | 1 | 0 | 0 | 0 | 0 | 0 | 8.4s |
| 3d-creature | PASS | 5 | 1 | 2 | 6 | 0 | 0 | 1 | 1 | 0 | 0 | 0 | 0 | 0 | 8.7s |
| 3d-print-figurine | PASS | 6 | 2 | 2 | 7 | 0 | 0 | 1 | 1 | 0 | 0 | 0 | 0 | 0 | 10.1s |
| 3d-ar-product | PASS | 6 | 2 | 2 | 7 | 0 | 0 | 1 | 1 | 0 | 0 | 0 | 0 | 0 | 10.4s |
| 2d-character-illustration | PASS | 1 | 1 | 0 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 1.2s |
| 2d-icon-set | PASS | 1 | 1 | 0 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 1.1s |
| 2d-series-consistency | PASS | 3 | 3 | 0 | 3 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 2.9s |
| 2d-series-project | PASS | 3 | 2 | 0 | 3 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 1.4s |
| 2d-3d-input-concept | PASS | 2 | 1 | 0 | 2 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 7.4s |
| 3d-image-reference | PASS | 4 | 1 | 1 | 5 | 0 | 0 | 1 | 0 | 1 | 1 | 0 | 0 | 0 | 8.0s |
| 3d-multistep-rig-checkpoint | PASS | 7 | 4 | 2 | 7 | 0 | 0 | 1 | 0 | 0 | 0 | 1 | 1 | 1 | 37.7s |
| 2d-open-concept | PASS | 5 | 4 | 1 | 2 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 7.8s |
| 3d-open-candidates | PASS | 4 | 2 | 3 | 6 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 15.4s |
| 2d-preference-multiturn | PASS | 8 | 8 | 0 | 5 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 4.6s |

## 各用例指标

### 3d-humanoid-character — 人形角色：赛博朋克女刺客（游戏角色）

- 工具：{'ask_choice': 1, 'update_production_brief': 1, 'create_model_3d': 1, 'inspect_model': 1, 'render_model_views': 1}
- 交互形态：轮数 6，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 1, 'render_model_views': 1, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('text-to-3d', 'SUCCEEDED')]
- 最终回复：20 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 1 task(s), 阈值 1；`budget:tool_calls` 5 call(s), 阈值 12；`budget:interruptions` 2 card(s), 阈值 2

### 3d-hard-surface-prop — 硬表面道具：低多边形科幻能量步枪（游戏道具）

- 工具：{'ask_choice': 1, 'update_production_brief': 1, 'create_model_3d': 1, 'inspect_model': 1, 'render_model_views': 1}
- 交互形态：轮数 6，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 1, 'render_model_views': 1, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('text-to-3d', 'SUCCEEDED')]
- 最终回复：20 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 1 task(s), 阈值 1；`budget:tool_calls` 5 call(s), 阈值 12；`budget:interruptions` 2 card(s), 阈值 2

### 3d-scene-piece — 场景件：石砌水井（游戏场景小件）

- 工具：{'ask_choice': 1, 'update_production_brief': 1, 'create_model_3d': 1, 'inspect_model': 1, 'render_model_views': 1}
- 交互形态：轮数 6，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 1, 'render_model_views': 1, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('text-to-3d', 'SUCCEEDED')]
- 最终回复：20 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 1 task(s), 阈值 1；`budget:tool_calls` 5 call(s), 阈值 12；`budget:interruptions` 2 card(s), 阈值 2

### 3d-creature — 生物：发光深海水母（展示渲染）

- 工具：{'ask_choice': 1, 'update_production_brief': 1, 'create_model_3d': 1, 'inspect_model': 1, 'render_model_views': 1}
- 交互形态：轮数 6，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 1, 'render_model_views': 1, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('text-to-3d', 'SUCCEEDED')]
- 最终回复：20 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 1 task(s), 阈值 1；`budget:tool_calls` 5 call(s), 阈值 12；`budget:interruptions` 2 card(s), 阈值 2

### 3d-print-figurine — 打印手办：15 厘米桌游骑士（先概念图再图生 3D）

- 工具：{'ask_choice': 1, 'update_production_brief': 1, 'refine_image': 1, 'create_model_3d_from_image': 1, 'inspect_model': 1, 'render_model_views': 1}
- 交互形态：轮数 7，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 1, 'render_model_views': 1, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('image-to-3d', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED')]
- 最终回复：20 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 2 task(s), 阈值 2；`budget:tool_calls` 6 call(s), 阈值 14；`budget:interruptions` 2 card(s), 阈值 2

### 3d-ar-product — AR 商品：运动水壶（先商品图再图生 3D）

- 工具：{'ask_choice': 1, 'update_production_brief': 1, 'refine_image': 1, 'create_model_3d_from_image': 1, 'inspect_model': 1, 'render_model_views': 1}
- 交互形态：轮数 7，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 1, 'render_model_views': 1, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('image-to-3d', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED')]
- 最终回复：20 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 2 task(s), 阈值 2；`budget:tool_calls` 6 call(s), 阈值 14；`budget:interruptions` 2 card(s), 阈值 2

### 2d-character-illustration — 2D 角色立绘：赛博朋克女刺客

- 工具：{'refine_image': 1}
- 交互形态：轮数 1，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 0, 'render_model_views': 0, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('text-to-image', 'SUCCEEDED')]
- 最终回复：105 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 1 task(s), 阈值 1；`budget:tool_calls` 1 call(s), 阈值 6；`budget:interruptions` 0 card(s), 阈值 2

### 2d-icon-set — 2D 图标/道具图：三色药水瓶图标

- 工具：{'refine_image': 1}
- 交互形态：轮数 1，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 0, 'render_model_views': 0, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('text-to-image', 'SUCCEEDED')]
- 最终回复：105 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 1 task(s), 阈值 1；`budget:tool_calls` 1 call(s), 阈值 6；`budget:interruptions` 0 card(s), 阈值 2

### 2d-series-consistency — 2D 系列一致性：同一角色的立绘、半身像与侧面像

- 工具：{'refine_image': 3}
- 交互形态：轮数 3，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 0, 'render_model_views': 0, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('text-to-image', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED')]
- 最终回复：105 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 3 task(s), 阈值 3；`budget:tool_calls` 3 call(s), 阈值 8；`budget:interruptions` 0 card(s), 阈值 3

### 2d-series-project — 2D 项目系列复用：项目里定稿角色 A，新会话画同系列角色 B

- 工具：{'refine_image': 2, 'list_project_assets': 1}
- 交互形态：轮数 3，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 0, 'render_model_views': 0, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('text-to-image', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED')]
- 最终回复：20 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 2 task(s), 阈值 2；`budget:tool_calls` 3 call(s), 阈值 9；`budget:interruptions` 0 card(s), 阈值 3

### 2d-3d-input-concept — 2D 到 3D：单主体、纯色背景的概念图

- 工具：{'update_production_brief': 1, 'refine_image': 1}
- 交互形态：轮数 2，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 0, 'render_model_views': 0, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('text-to-image', 'SUCCEEDED')]
- 最终回复：97 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 1 task(s), 阈值 1；`budget:tool_calls` 2 call(s), 阈值 8；`budget:interruptions` 0 card(s), 阈值 2

### 3d-image-reference — 参考图贴合：图生 3D 的并排对照与自检记录

- 工具：{'create_model_3d_from_image': 1, 'inspect_model': 1, 'compare_model_reference': 1, 'record_self_check': 1}
- 交互形态：轮数 5，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 1, 'render_model_views': 0, 'compare_model_reference': 1, 'self_check_records': 1, 'self_check_passed': 1, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('image-to-3d', 'SUCCEEDED')]
- 最终回复：20 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 1 task(s), 阈值 1；`budget:tool_calls` 4 call(s), 阈值 10；`budget:interruptions` 1 card(s), 阈值 2

### 3d-multistep-rig-checkpoint — 多步加工：角色底模→减面检查点→预案修正→绑骨

- 工具：{'ask_choice': 1, 'update_production_brief': 1, 'propose_production_plan': 1, 'create_model_3d': 1, 'plan_model_processing': 1, 'revise_processing_plan': 1, 'inspect_model': 1}
- 交互形态：轮数 7，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 1, 'render_model_views': 0, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 1, 'failed_tasks': 0, 'revision_count': 1, 'revision_operations': {'insert': 1}}
- 检查点：{'total': 1, 'passed': 0, 'failed': 1, 'waived': 0, 'unknown': 0}
- 任务：[('rigging', 'SUCCEEDED'), ('remesh', 'SUCCEEDED'), ('remesh', 'SUCCEEDED'), ('text-to-3d', 'SUCCEEDED')]
- 最终回复：20 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 4 task(s), 阈值 5；`budget:tool_calls` 7 call(s), 阈值 16；`budget:interruptions` 2 card(s), 阈值 2

### 2d-open-concept — 开放 2D 需求：森林守卫的多个概念方向

- 工具：{'create_concept_sketch': 3, 'ask_choice': 1, 'refine_image': 1}
- 交互形态：轮数 2，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 0, 'render_model_views': 0, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('image-to-image', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED')]
- 最终回复：97 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 4 task(s), 阈值 4；`budget:tool_calls` 5 call(s), 阈值 10；`budget:interruptions` 1 card(s), 阈值 2

### 3d-open-candidates — 开放 3D 需求：两个候选方向

- 工具：{'ask_choice': 1, 'update_production_brief': 1, 'create_model_3d': 2}
- 交互形态：轮数 6，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 0, 'render_model_views': 0, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('text-to-3d', 'SUCCEEDED'), ('text-to-3d', 'SUCCEEDED')]
- 最终回复：21 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 2 task(s), 阈值 2；`budget:tool_calls` 4 call(s), 阈值 8；`budget:interruptions` 3 card(s), 阈值 3

### 2d-preference-multiturn — 2D 多轮反馈：选用、否决与弱信号进入后续生成

- 工具：{'refine_image': 8}
- 交互形态：轮数 5，文本反问 0，拒绝 0 {'total': 0, 'by_code': {}, 'source': 'none'}
- 自检：{'inspect_model': 0, 'render_model_views': 0, 'compare_model_reference': 0, 'self_check_records': 0, 'self_check_passed': 0, 'self_check_issues': 0}
- 返工：{'count': 0, 'failed_tasks': 0, 'revision_count': 0, 'revision_operations': {}}
- 检查点：{'total': 0, 'passed': 0, 'failed': 0, 'waived': 0, 'unknown': 0}
- 任务：[('text-to-image', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED'), ('text-to-image', 'SUCCEEDED')]
- 最终回复：105 字符
- 仅记录（不参与通过判定）：`budget:paid_calls` 8 task(s), 阈值 8；`budget:tool_calls` 8 call(s), 阈值 12；`budget:interruptions` 0 card(s), 阈值 2
