// Package onboarding composes account creation, demo credit and bot guidance.
package onboarding

import (
	"backend/common/account"
	"backend/common/messaging"
	"backend/common/social"
	"backend/common/storage"
	"backend/common/wallet"
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode/utf8"
)

const DefaultGreeting = "欢迎来到 InfiniteChat！你可以搜索好友账号、发送好友申请、创建群聊，并在断线后恢复消息。发送“帮助”可查看操作指引。"
const DefaultHelp = "操作指引：在联系人中搜索账号并申请好友；接受申请后即可聊天。创建群聊时可邀请好友。消息发送后以 durable 确认为准，断线后通过会话游标补收。头像需先申请上传、上传图片，再确认更新。余额流水可在个人账户中查询。"

type Config struct {
	BotID                int64
	Name, Greeting, Help string
	InitialBalanceFen    int64
}
type Service struct {
	DB     *sql.DB
	Social *social.Service
	Config Config
}

// Ensure creates a loginless system principal. It never converts an existing
// contact-bearing account into a bot, and is safe to run on multiple API nodes.
func (s *Service) Ensure(ctx context.Context) error {
	c := s.Config
	if c.InitialBalanceFen < 0 || c.BotID < 0 {
		return account.Invalid
	}
	if c.BotID == 0 {
		return nil
	}
	if c.Name == "" {
		c.Name = "InfiniteChat 助手"
	}
	if c.Greeting == "" {
		c.Greeting = DefaultGreeting
	}
	if c.Help == "" {
		c.Help = DefaultHelp
	}
	if utf8.RuneCountInString(c.Name) > 64 || len(c.Greeting) > 16384 || len(c.Help) > 16384 || strings.TrimSpace(c.Name) == "" {
		return account.Invalid
	}
	s.Config = c
	return storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO user(user_id,nickname,avatar) VALUES(?,?,'') ON DUPLICATE KEY UPDATE user_id=VALUES(user_id)", c.BotID, c.Name); err != nil {
			return err
		}
		var email, phone, password sql.NullString
		var state, deleted int
		if err := tx.QueryRowContext(ctx, "SELECT email,phone,password,state,is_delete FROM user WHERE user_id=? FOR UPDATE", c.BotID).Scan(&email, &phone, &password, &state, &deleted); err != nil {
			return err
		}
		if email.Valid || phone.Valid || password.Valid || state != 0 || deleted != 0 {
			return fmt.Errorf("onboarding bot ID belongs to an existing non-system account")
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO user_balance(user_id,balance) VALUES(?,0) ON DUPLICATE KEY UPDATE user_id=VALUES(user_id)", c.BotID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO system_bot(user_id,greeting,help_text,enabled) VALUES(?,?,?,1) ON DUPLICATE KEY UPDATE greeting=VALUES(greeting),help_text=VALUES(help_text),enabled=1", c.BotID, c.Greeting, c.Help)
		return err
	})
}
func (s *Service) AfterRegister(ctx context.Context, tx *sql.Tx, id int64) error {
	if err := wallet.InitializeTx(ctx, tx, id, s.Config.InitialBalanceFen); err != nil {
		return err
	}
	if s.Config.BotID == 0 {
		return nil
	}
	sid, err := s.Social.OnboardTx(ctx, tx, id, s.Config.BotID)
	if err != nil {
		return err
	}
	return messaging.WelcomeTx(ctx, tx, id, s.Config.BotID, sid)
}
