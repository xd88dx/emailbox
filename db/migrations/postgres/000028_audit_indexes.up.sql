-- 审计补齐的索引：账号列表其余排序（sort_order / last_refresh_at，
-- 000027 只覆盖了 created_at 与 email 两种），以及任务/事件/刷新日志
-- 按租户与时间查询、按时间清理的路径，避免全表扫描占单连接。
CREATE INDEX idx_mail_accounts_list_sort_order
    ON mail_accounts(tenant_id, ((unread_count > 0)) DESC, sort_order ASC, id)
    WHERE deleted_at IS NULL;
CREATE INDEX idx_mail_accounts_list_last_refresh
    ON mail_accounts(tenant_id, ((unread_count > 0)) DESC, last_refresh_at DESC, id)
    WHERE deleted_at IS NULL;
CREATE INDEX idx_jobs_tenant_created ON jobs(tenant_id, created_at DESC);
CREATE INDEX idx_job_events_created ON job_events(created_at);
CREATE INDEX idx_refresh_logs_created ON mail_refresh_logs(created_at);
CREATE INDEX idx_job_items_account ON job_items(account_id);
