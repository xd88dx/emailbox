-- 与 SQLite 侧同一组列表排序索引（见 sqlite 000027 的说明）。
CREATE INDEX idx_mail_accounts_list_created
    ON mail_accounts(tenant_id, ((unread_count > 0)) DESC, created_at DESC, id)
    WHERE deleted_at IS NULL;
CREATE INDEX idx_mail_accounts_list_email
    ON mail_accounts(tenant_id, ((unread_count > 0)) DESC, email_normalized ASC, id)
    WHERE deleted_at IS NULL;
