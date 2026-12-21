-- 账号列表的默认排序是「有未读置顶 + 添加时间倒序」（或邮箱字母序）。
-- 此前没有能服务这个 ORDER BY 的索引：每个租户几万个账号时，
-- 每次翻页都要把该租户全部行扫出来做临时 B 树排序（实测 3 万行约 16ms，
-- 且占着 SQLite 单连接，后面的请求全排队）。
-- 表达式索引把 (unread_count > 0) 这一段也纳入键序，排序直接走索引。
CREATE INDEX idx_mail_accounts_list_created
    ON mail_accounts(tenant_id, (unread_count > 0) DESC, created_at DESC, id)
    WHERE deleted_at IS NULL;
CREATE INDEX idx_mail_accounts_list_email
    ON mail_accounts(tenant_id, (unread_count > 0) DESC, email_normalized ASC, id)
    WHERE deleted_at IS NULL;
