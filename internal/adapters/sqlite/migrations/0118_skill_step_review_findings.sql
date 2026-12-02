-- 0118: 三视图被拒视角保存自动检查的失败项（#691）。
--
-- 自动一致性检查原先只落 review（accepted/rejected），失败原因要重新读图才能算出。
-- 新列保存拒绝时的失败项 JSON（检查项名、实测、要求、对照视角），不存拼好的文字；
-- 文字由读取方按 Product Schema 的 three_view.consistency.reasons 拼。
-- 只新增列：旧数据取空串，表示没有保存失败项，投影不显示原因、也不为此回头读图。
-- 重开新一次尝试（RestartSkillStep）时随 review 一起清空。
ALTER TABLE skill_run_steps ADD COLUMN review_findings_json TEXT NOT NULL DEFAULT '';
