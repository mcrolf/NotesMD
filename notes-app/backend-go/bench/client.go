package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// call is one API request. Token and Body are optional.
type call struct {
	method, path, token string
	body                string
	headers             map[string]string
}

// reply is what the API answered.
type reply struct {
	status int
	header http.Header
	body   string
}

var httpClient = &http.Client{Timeout: 30 * time.Second}

func send(target string, c call) (reply, error) {
	request, err := http.NewRequest(c.method, target+c.path, strings.NewReader(c.body))
	if err != nil {
		return reply{}, err
	}
	if c.body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	for name, value := range c.headers {
		request.Header.Set(name, value)
	}
	response, err := httpClient.Do(request)
	if err != nil {
		return reply{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	return reply{status: response.StatusCode, header: response.Header, body: string(body)}, err
}

// sendExpecting fails on any other status. The error leaves out the body, which may hold a token.
func sendExpecting(status int, target string, c call) (reply, error) {
	got, err := send(target, c)
	if err != nil {
		return got, err
	}
	if got.status != status {
		return got, fmt.Errorf("%s %s: got status %d, want %d", c.method, c.path, got.status, status)
	}
	return got, nil
}

func login(target, username, password string) (string, error) {
	got, err := sendExpecting(http.StatusOK, target, call{
		method: "POST", path: "/api/auth/login", body: credentialsJSON(username, password)})
	if err != nil {
		return "", err
	}
	return stringField(got.body, "accessToken")
}

func credentialsJSON(username, password string) string {
	return toJSON(map[string]string{"username": username, "password": password})
}

func noteJSON(title, content string) string {
	return toJSON(map[string]string{"title": title, "contentMarkdown": content})
}

func toJSON(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

func stringField(body, field string) (string, error) {
	var fields map[string]any
	if err := json.Unmarshal([]byte(body), &fields); err != nil {
		return "", errors.New("response is not a JSON object")
	}
	value, ok := fields[field].(string)
	if !ok {
		return "", fmt.Errorf("response has no %q text field", field)
	}
	return value, nil
}
