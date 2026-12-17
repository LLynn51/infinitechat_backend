package main

import (
	"errors"
	"fmt"
	ws "github.com/gorilla/websocket"
	"net"
	"time"
)

func (r *runner) authLifecycle(conn *ws.Conn, a, c login) error {
	var rotated login
	if err := r.json("POST", "/api/user/auth/refresh", "", map[string]string{"refreshToken": a.Refresh}, &rotated); err != nil {
		return err
	}
	if _, err := r.call("GET", "/api/user/getUserInfo", a.Token, nil, 401); err != nil {
		return err
	}
	if err := r.json("GET", "/api/user/getUserInfo", rotated.Token, nil, nil); err != nil {
		return err
	}
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	// Skip already queued data; the revoked socket must close promptly.
	closed := false
	for i := 0; i < 100; i++ {
		if _, _, err := conn.ReadMessage(); err != nil {
			var network net.Error
			if errors.As(err, &network) && network.Timeout() {
				return fmt.Errorf("revoked WS remained open")
			}
			closed = true
			break
		}
	}
	if !closed {
		return fmt.Errorf("refresh did not revoke old WS")
	}
	if err := r.json("POST", "/api/user/logout", rotated.Token, nil, nil); err != nil {
		return err
	}
	if _, err := r.call("GET", "/api/user/getUserInfo", rotated.Token, nil, 401); err != nil {
		return err
	}
	code, err := r.code(c.Account, "login")
	if err != nil {
		return err
	}
	var codeLogin login
	if err := r.json("POST", "/api/user/loginCode", "", map[string]string{"account": c.Account, "code": code}, &codeLogin); err != nil {
		return err
	}
	reset, err := r.code(c.Account, "reset")
	if err != nil {
		return err
	}
	password := r.password + "x"
	if err := r.json("POST", "/api/user/updatePassword", "", map[string]string{"account": c.Account, "password": password, "confirmPassword": password, "code": reset}, nil); err != nil {
		return err
	}
	if _, err := r.call("GET", "/api/user/getUserInfo", codeLogin.Token, nil, 401); err != nil {
		return err
	}
	if err := r.json("POST", "/api/user/loginPassword", "", map[string]string{"account": c.Account, "password": password}, nil); err != nil {
		return err
	}
	r.step("token rotation, WS/logout revocation, email login and password reset")
	return nil
}
