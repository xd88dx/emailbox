-- 存量修正：服务商识别表后来新增的域名（如新浪 sina.com），
-- 早先导入的账号 provider 还停在 custom。按域名把 custom 的已知服务商
-- 账号改回正确 code；只动 provider，不碰凭据、主机与账号类型。
UPDATE mail_accounts SET provider = 'outlook'
 WHERE provider = 'custom' AND (email_normalized LIKE '%@outlook.com'
    OR email_normalized LIKE '%@hotmail.com' OR email_normalized LIKE '%@live.com'
    OR email_normalized LIKE '%@live.cn');
UPDATE mail_accounts SET provider = 'gmail'
 WHERE provider = 'custom' AND (email_normalized LIKE '%@gmail.com'
    OR email_normalized LIKE '%@googlemail.com');
UPDATE mail_accounts SET provider = 'qq'
 WHERE provider = 'custom' AND (email_normalized LIKE '%@qq.com'
    OR email_normalized LIKE '%@foxmail.com');
UPDATE mail_accounts SET provider = '163'
 WHERE provider = 'custom' AND email_normalized LIKE '%@163.com';
UPDATE mail_accounts SET provider = '126'
 WHERE provider = 'custom' AND email_normalized LIKE '%@126.com';
UPDATE mail_accounts SET provider = 'yahoo'
 WHERE provider = 'custom' AND (email_normalized LIKE '%@yahoo.com'
    OR email_normalized LIKE '%@yahoo.co.jp' OR email_normalized LIKE '%@yahoo.co.uk');
UPDATE mail_accounts SET provider = '2925'
 WHERE provider = 'custom' AND email_normalized LIKE '%@2925.com';
UPDATE mail_accounts SET provider = 'sina'
 WHERE provider = 'custom' AND (email_normalized LIKE '%@sina.com'
    OR email_normalized LIKE '%@sina.cn');
