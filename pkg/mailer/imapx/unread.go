package imapx

import (
	"context"
	"strings"

	"emailbox/pkg/mailer"

	"github.com/emersion/go-imap/v2"
)

// UnreadCount 实现 mailer.UnreadCounter。
//
// 用 STATUS 而不是 SELECT + SEARCH UNSEEN:STATUS 是一条只读元数据命令,
// 不会像 SELECT 那样改变会话的「当前邮箱」状态,也不需要取回任何邮件内容。
// 收件箱与垃圾箱分开查、分开返回：列表角标按用户本机偏好决定显示
// 收件箱数还是两者之和（「已收信」口径），协议层不替前端做这个决定。
func (c *Client) UnreadCount(ctx context.Context, cred mailer.Credential) (mailer.UnreadCounts, error) {
	return withSession(ctx, c, cred, func(_ context.Context, s *session) (mailer.UnreadCounts, error) {
		return c.unreadCounts(s, cred)
	})
}

// unreadCounts 在已有会话里取收件箱+垃圾箱未读数，供列表顺带查询复用。
func (c *Client) unreadCounts(s *session, cred mailer.Credential) (mailer.UnreadCounts, error) {
	inbox, err := c.statusUnseen(s, "INBOX")
	if err != nil {
		return mailer.UnreadCounts{}, errorf(c.cfg.Channel, mailer.ErrKindProviderError, err, "查询收件箱未读数失败")
	}
	junk, err := c.junkUnseen(s, cred)
	if err != nil {
		return mailer.UnreadCounts{}, err
	}
	return mailer.UnreadCounts{Inbox: inbox, Junk: junk}, nil
}

func (c *Client) statusUnseen(s *session, mailbox string) (int, error) {
	data, err := s.imap.Status(mailbox, &imap.StatusOptions{NumUnseen: true}).Wait()
	if err != nil {
		return 0, err
	}
	// 服务商没有回 UNSEEN 时按 0 处理:缺这个数字不影响账号可用性判断。
	if data.NumUnseen == nil {
		return 0, nil
	}
	return int(*data.NumUnseen), nil
}

// junkUnseen 查垃圾箱未读数。垃圾箱的真实名字各家不同（Junk / Spam /
// [Gmail]/Spam / UTF-7 编码的中文名…），解析顺序与 selectFolder 一致：
// 池里缓存的上次命中名、服务商候选表、LIST 后按别名打分。区别是这里用
// STATUS 试名字而不是 SELECT——试错不改变会话的当前邮箱。
//
// 全部试完仍找不到垃圾箱时按 0 处理而不是报错：有些服务商确实没有垃圾箱，
// 为此把整个收信检查标失败，代价比少一个垃圾箱计数大得多。LIST 本身失败
// 则报错——那说明连接或权限出了问题，报出来的数不可信。
func (c *Client) junkUnseen(s *session, cred mailer.Credential) (int, error) {
	folderKey := ""
	if c.cfg.Pool != nil && c.cfg.PoolScope != "" {
		folderKey = c.cfg.PoolScope + "\x00" + c.cfg.Channel + "\x00" + string(mailer.FolderJunk)
		if name := c.cfg.Pool.folderFor(folderKey); name != "" {
			if count, err := c.statusUnseen(s, name); err == nil {
				return count, nil
			}
			c.cfg.Pool.forgetFolder(folderKey)
		}
	}
	remember := func(name string) {
		if folderKey != "" {
			c.cfg.Pool.rememberFolder(folderKey, name)
		}
	}
	for _, name := range FolderCandidates(providerCode(cred), mailer.FolderJunk) {
		if count, err := c.statusUnseen(s, name); err == nil {
			remember(name)
			return count, nil
		}
	}
	mailboxes, err := listMailboxes(s.imap)
	if err != nil {
		return 0, errorf(c.cfg.Channel, mailer.ErrKindProviderError, err, "查询垃圾箱未读数失败")
	}
	for _, match := range MatchFolders(mailer.FolderJunk, mailboxes) {
		if count, err := c.statusUnseen(s, match.Name); err == nil {
			remember(match.Name)
			return count, nil
		}
	}
	return 0, nil
}

// MarkAllRead 实现 mailer.AllReadMarker:遍历所有可选文件夹,把邮件标为 \Seen。
//
// 逐个文件夹处理而不是只查收件箱——用户要的是「选中邮箱里所有邮件」。
// 单个文件夹失败不中止其余文件夹,但最后必须报错:部分成功如果被当成成功,
// 用户会以为整个账号都清完了。
func (c *Client) MarkAllRead(ctx context.Context, cred mailer.Credential) error {
	_, err := withSession(ctx, c, cred, func(_ context.Context, s *session) (struct{}, error) {
		entries, err := s.imap.List("", "*", nil).Collect()
		if err != nil {
			return struct{}{}, errorf(c.cfg.Channel, mailer.ErrKindProviderError, err, "列出邮箱文件夹失败")
		}

		var failed []string
		var lastErr error
		for _, entry := range entries {
			// \Noselect 的条目只是层级占位,不是真实邮箱,SELECT 一定失败。
			if hasMailboxAttr(entry.Attrs, imap.MailboxAttrNoSelect) {
				continue
			}
			data, err := s.imap.Select(entry.Mailbox, nil).Wait()
			if err != nil {
				failed = append(failed, entry.Mailbox)
				lastErr = err
				continue
			}
			// 空文件夹对 1:* 的行为各家不一,直接跳过最省事。
			if data.NumMessages == 0 {
				continue
			}
			var seq imap.SeqSet
			seq.AddRange(1, 0) // 1:*
			if err := s.imap.Store(seq, &imap.StoreFlags{
				Op:     imap.StoreFlagsAdd,
				Silent: true,
				Flags:  []imap.Flag{imap.FlagSeen},
			}, nil).Close(); err != nil {
				failed = append(failed, entry.Mailbox)
				lastErr = err
			}
		}

		if len(failed) > 0 {
			e := errorf(c.cfg.Channel, mailer.ErrKindProviderError, lastErr,
				"有 %d 个文件夹标记已读失败", len(failed))
			e.Detail = strings.Join(failed, ", ")
			return struct{}{}, e
		}
		return struct{}{}, nil
	})
	return err
}

func hasMailboxAttr(attrs []imap.MailboxAttr, want imap.MailboxAttr) bool {
	for _, attr := range attrs {
		if attr == want {
			return true
		}
	}
	return false
}
