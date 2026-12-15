// Package mail
package mail

import (
	"net/smtp"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
)

func SendMail(to []string, msg []byte) error {
	auth := smtp.PlainAuth("", conf.App.SMTPFrom, conf.App.SMTPPassword, conf.App.SMTPHost)
	return smtp.SendMail(conf.App.SMTPAddr, auth, conf.App.SMTPFrom, to, msg)
}
