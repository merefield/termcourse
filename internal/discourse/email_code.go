package discourse

import (
	"errors"
	"net/http"
)

const (
	emailLoginChallengePath = "/session/hp.json"
	emailLoginRequestPath   = "/session/login-code.json"
	emailLoginVerifyPath    = "/session/login-code/verify.json"
)

var errEmailLoginChallenge = errors.New("invalid email sign-in challenge")

func (c *Client) RequestEmailLoginCode(email string) (JSON, error) {
	if _, err := c.EnsureCSRF(); err != nil {
		return nil, err
	}
	challengeResponse, err := c.getJSON(emailLoginChallengePath, nil)
	if err != nil {
		return nil, err
	}
	value, _ := challengeResponse["value"].(string)
	challenge, _ := challengeResponse["challenge"].(string)
	if value == "" || challenge == "" {
		return nil, errEmailLoginChallenge
	}
	// Respond to the forum's session challenge as the web sign-in form does.
	reversed := []rune(challenge)
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	return c.requestJSON(http.MethodPost, emailLoginRequestPath, JSON{
		"email": email, "password_confirmation": value, "challenge": string(reversed),
	})
}

func (c *Client) VerifyEmailLoginCode(email, code, secondFactor string, method int) (JSON, error) {
	payload := JSON{"email": email, "code": code}
	if secondFactor != "" {
		payload["second_factor_token"] = secondFactor
		payload["second_factor_method"] = method
	}
	data, err := c.requestJSON(http.MethodPost, emailLoginVerifyPath, payload)
	if err != nil {
		return nil, err
	}
	if Map(data["user"]) != nil || data["success"] == "OK" || data["success"] == true {
		// Subsequent write requests need the CSRF token for the signed-in session.
		c.mu.Lock()
		c.csrf = ""
		c.mu.Unlock()
		if _, err := c.EnsureCSRF(); err != nil {
			return nil, err
		}
	}
	return data, nil
}
