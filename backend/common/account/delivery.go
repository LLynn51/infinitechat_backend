package account

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strings"
	"time"
)

type DeliveryConfig struct {
	SMTPHost       string
	SMTPPort       int
	SMTPUser       string
	SMTPPassword   string
	SMTPFrom       string
	SMTPRequireTLS bool
	// SMTPInsecureLocal permits an unauthenticated development sink on a private
	// container network. Production relays must keep SMTPRequireTLS enabled.
	SMTPInsecureLocal bool
	SMSURL            string
	SMSKey            string
}
type Delivery struct {
	Config DeliveryConfig
	Client *http.Client
}

func (d *Delivery) Send(ctx context.Context, recipient, purpose, code string) error {
	if strings.Contains(recipient, "@") {
		return d.email(ctx, recipient, purpose, code)
	}
	if d.Config.SMSURL == "" {
		return errors.New("SMS provider is not configured")
	}
	u, err := url.Parse(d.Config.SMSURL)
	if err != nil || u.Host == "" {
		return errors.New("invalid SMS provider URL")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && isLoopback(u.Hostname())) {
		return errors.New("SMS provider requires HTTPS")
	}
	payload, err := json.Marshal(map[string]string{"phone": recipient, "purpose": purpose, "code": code})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+d.Config.SMSKey)
	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("SMS delivery failed")
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errors.New("SMS provider rejected delivery")
	}
	return nil
}
func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}
func (d *Delivery) email(ctx context.Context, to, purpose, code string) error {
	c := d.Config
	if c.SMTPHost == "" || c.SMTPFrom == "" {
		return errors.New("SMTP is not configured")
	}
	if strings.ContainsAny(c.SMTPFrom, "\r\n") {
		return errors.New("invalid SMTP sender")
	}
	if !c.SMTPRequireTLS && !isLoopback(c.SMTPHost) && (!c.SMTPInsecureLocal || c.SMTPUser != "" || c.SMTPPassword != "") {
		return errors.New("remote SMTP requires TLS")
	}
	port := c.SMTPPort
	if port == 0 {
		port = 587
	}
	conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(c.SMTPHost, fmt.Sprint(port)))
	if err != nil {
		return errors.New("SMTP connection failed")
	}
	defer conn.Close()
	deadline := time.Now().Add(10 * time.Second)
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	conn.SetDeadline(deadline)
	client, err := smtp.NewClient(conn, c.SMTPHost)
	if err != nil {
		return errors.New("SMTP negotiation failed")
	}
	defer client.Close()
	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{ServerName: c.SMTPHost, MinVersion: tls.VersionTLS12}); err != nil {
			return errors.New("SMTP TLS failed")
		}
	} else if c.SMTPRequireTLS {
		return errors.New("SMTP server does not offer STARTTLS")
	}
	if c.SMTPUser != "" {
		if err := client.Auth(smtp.PlainAuth("", c.SMTPUser, c.SMTPPassword, c.SMTPHost)); err != nil {
			return errors.New("SMTP authentication failed")
		}
	}
	if err := client.Mail(c.SMTPFrom); err != nil {
		return errors.New("SMTP sender rejected")
	}
	if err := client.Rcpt(to); err != nil {
		return errors.New("SMTP recipient rejected")
	}
	writer, err := client.Data()
	if err != nil {
		return errors.New("SMTP message rejected")
	}
	_, err = fmt.Fprintf(writer, "From: %s\r\nTo: %s\r\nSubject: InfiniteChat verification (%s)\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\nYour verification code is %s. It expires in 5 minutes.\r\n", c.SMTPFrom, to, purpose, code)
	if err != nil {
		return errors.New("SMTP message failed")
	}
	if err := writer.Close(); err != nil {
		return errors.New("SMTP delivery failed")
	}
	return client.Quit()
}
