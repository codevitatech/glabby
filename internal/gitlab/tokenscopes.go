package gitlab

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	gl "gitlab.com/gitlab-org/api/client-go"

	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/textsafe"
)

func (c *client) CurrentUser(ctx context.Context) (model.User, error) {
	u, _, err := c.rest.Users.CurrentUser(gl.WithContext(ctx))
	if err != nil {
		return model.User{}, err
	}
	if u == nil {
		return model.User{}, invalidResponse("current user")
	}
	return model.User{ID: int(u.ID), Username: textsafe.Ident(u.Username), Name: textsafe.Text(u.Name)}, nil
}

// TokenScopes returns the scopes of the current token: personal access tokens
// answer /personal_access_tokens/self, glab OAuth tokens /oauth/token/info
// (the former replies 400, 401 or 404 for them, which triggers the fallback).
func (c *client) TokenScopes(ctx context.Context) ([]string, error) {
	t, resp, err := c.rest.PersonalAccessTokens.GetSinglePersonalAccessToken(gl.WithContext(ctx))
	if err == nil {
		if t == nil {
			return nil, invalidResponse("token scopes")
		}
		return t.Scopes, nil
	}
	if resp == nil || (resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusBadRequest) {
		return nil, err
	}
	scopes, oerr := c.oauthScopes(ctx)
	if IsRedirectRefused(oerr) {
		// An SSO gate in front of everything but /api: the token was judged by
		// the first call, so report that answer, not the refused fallback.
		return nil, err
	}
	return scopes, oerr
}

func (c *client) oauthScopes(ctx context.Context) ([]string, error) {
	req, err := c.newRawRequest(ctx, http.MethodGet, c.baseURL+"/oauth/token/info", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, &HTTPError{StatusCode: resp.StatusCode, Op: "token info"}
	}
	var info struct {
		Scope []string `json:"scope"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info); err != nil {
		return nil, fmt.Errorf("token info: invalid response: %w", err)
	}
	return info.Scope, nil
}
