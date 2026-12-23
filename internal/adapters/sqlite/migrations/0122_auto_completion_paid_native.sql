-- 0122: 自动补齐记录按供应商单位分别记已花金额（#1081）。
--
-- meshy/processing/convert 改按供应商单位计价后，一次自动补齐的花费不再是旧积分
-- 整数。新列存每个单位各自的合计（JSON 数组：unit、unit_label、amount），不同
-- 单位不相加、不换算；空串表示没有按供应商单位花过钱。
--
-- 旧列 paid_credits 原样保留：升级前花掉的旧积分不改写、不折算，与 paid_runs
-- 一起继续约束该任务，升级不会让同一个任务再付一次。
-- 只新增一列。旧版本二进制拒绝打开更高版本的库，回滚须恢复升级前的数据库。
ALTER TABLE model_delivery_auto_completions ADD COLUMN paid_native_json TEXT NOT NULL DEFAULT '';
