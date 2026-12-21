-- 同一租户同时最多一个 pending 结账：并发双开（不同幂等键）此前靠
-- 「先查后插」挡不住，两个会话都能付款即双扣。部分唯一索引把保证
-- 下沉到数据库。建索引前先把存量重复 pending 中较旧的置 expired
-- （只留最新一条），否则已有脏数据的库迁移会直接失败。
UPDATE billing_checkout_sessions
SET status = 'expired', updated_at = CURRENT_TIMESTAMP
WHERE status = 'pending'
  AND EXISTS (
    SELECT 1 FROM billing_checkout_sessions newer
    WHERE newer.tenant_id = billing_checkout_sessions.tenant_id
      AND newer.status = 'pending'
      AND (newer.created_at > billing_checkout_sessions.created_at
        OR (newer.created_at = billing_checkout_sessions.created_at
          AND newer.id > billing_checkout_sessions.id))
  );
CREATE UNIQUE INDEX idx_billing_checkout_one_pending
    ON billing_checkout_sessions(tenant_id)
    WHERE status = 'pending';
