-- 未读数拆成收件箱与垃圾箱两份：列表角标按用户本机偏好显示
-- （收件箱口径或「已收信」= 收件箱+垃圾箱口径），后端只存两个原始数，
-- 偏好不进后端。存量行垃圾箱数未知，默认 0，下一次收信检查补齐。
ALTER TABLE mail_accounts ADD COLUMN junk_unread_count INTEGER NOT NULL DEFAULT 0;
