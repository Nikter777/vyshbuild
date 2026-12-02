package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"time"
)

const maxResponse = 16 << 20

type Client struct {
	baseURL string
	service string
	http    http.Client
}

func NewClient(baseURL, service string, timeout time.Duration) *Client {
	return &Client{
		baseURL: baseURL, service: service,
		http: http.Client{
			Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *Client) Call(ctx context.Context, method, path string, body io.Reader) ([]byte, *Problem) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, c.upstreamError("Не удалось сформировать внутренний запрос.", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, c.networkError(err)
	}
	defer resp.Body.Close()
	data, err := ReadLimited(resp.Body, maxResponse)
	if err != nil {
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return nil, c.networkError(err)
		}
		return nil, c.upstreamError("Сервис вернул неполный или слишком большой ответ.", err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return data, nil
	}

	var problem Problem
	if json.Unmarshal(data, &problem) != nil || problem.Code == "" || problem.Message == "" ||
		resp.StatusCode < 400 || resp.StatusCode >= 600 {
		return nil, c.upstreamError("Сервис вернул неожиданный HTTP-ответ.", errors.New(resp.Status))
	}
	problem.Status = resp.StatusCode
	if problem.Service == "" {
		problem.Service = c.service
	}
	if problem.Status == http.StatusInternalServerError {
		problem.Status = http.StatusBadGateway
	}
	return nil, &problem
}

func CallJSON[T any](ctx context.Context, c *Client, method, path string, body io.Reader) (T, *Problem) {
	var result T
	data, problem := c.Call(ctx, method, path, body)
	if problem != nil {
		return result, problem
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return result, c.upstreamError("Сервис вернул повреждённый JSON.", err)
	}
	return result, nil
}

func (c *Client) networkError(err error) *Problem {
	log.Printf("%s: %v", c.service, err)
	problem := Problem{Service: c.service, Status: http.StatusServiceUnavailable,
		Code: "service_unavailable", Message: "Нет связи с сервисом " + c.service + "."}
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		problem.Status = http.StatusGatewayTimeout
		problem.Code = "upstream_timeout"
		problem.Message = "Сервис " + c.service + " не ответил вовремя."
	}
	return &problem
}

func (c *Client) InvalidResponse(message string) *Problem {
	return &Problem{
		Status: http.StatusBadGateway, Code: "invalid_upstream_response", Message: message, Service: c.service,
	}
}

func (c *Client) upstreamError(message string, err error) *Problem {
	log.Printf("%s: %v", c.service, err)
	return c.InvalidResponse(message)
}
