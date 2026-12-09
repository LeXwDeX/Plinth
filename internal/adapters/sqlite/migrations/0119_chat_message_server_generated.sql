-- 0119: 服务端自己写的用户角色消息打标记（#962）。
--
-- 生产清单 runner 每轮自动续跑的文本也存成 user 角色消息；自检的轮次、渲染与
-- 修正上限从“用户最近一条消息”起算，这类消息不是用户写的，不应重置计数。
-- 新列为 1 表示该消息由服务端生成。
-- 只新增列：0119 之前的消息取 0，按用户消息处理（旧口径不变，不回填；新续跑从
-- 升级后起不再重置计数）。
ALTER TABLE go_chat_messages ADD COLUMN server_generated INTEGER NOT NULL DEFAULT 0;
