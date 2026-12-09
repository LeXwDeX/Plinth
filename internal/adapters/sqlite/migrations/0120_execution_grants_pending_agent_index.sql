-- 0120: 待批准的 Agent 授权（三视图批准卡）的局部索引（#906）。
--
-- 后台巡检按请求 ID 分批读「待批准的 Agent 授权」，找回合已结束或已过期的
-- 三视图卡；execution_grants 只增不减，原来的读法要沿主键从游标起扫过所有授权
-- 行。索引只收 status='pending' 且 source='agent_human_decision' 的行，体量
-- 是待批准卡的数量；条件必须与 skill_grant_orphans.go 的 skillCardWaiting 字面一致，
-- 优化器才会选它。只新增索引，不改表结构与数据，不影响回滚。
CREATE INDEX execution_grants_pending_agent ON execution_grants(request_id)
    WHERE status = 'pending' AND source = 'agent_human_decision';
