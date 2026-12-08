package httpguard

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/Laisky/go-chaining"
	glog "github.com/Laisky/go-utils/v7/log"
	"github.com/Laisky/zap"
	"github.com/valyala/fasthttp"
)

var (
	httpClient = &http.Client{ // default http client
		Transport: &http.Transport{
			MaxIdleConnsPerHost: 20,
		},
		Timeout: time.Duration(30) * time.Second,
	}
)

type Backend struct{}

func NewBackend() *Backend {
	return &Backend{}
}

func (b *Backend) Entrypoint(c *chaining.Chain) (ret interface{}, err error) {
	ctx := c.GetVal().(*CtxMeta)
	url := Settings.GetString("backend") + string(ctx.Ctx.RequestURI())
	glog.Shared.Debug("request to backend for url", zap.String("url", url))
	if Settings.GetBool("dry") {
		return ctx, nil
	}

	err = b.RequestBackend(ctx.Ctx, url)
	if err != nil {
		ctx.Ctx.Response.SetStatusCode(fasthttp.StatusBadGateway)
		fmt.Fprintln(ctx.Ctx, "try to request backend got error")
		return nil, fmt.Errorf("request backend: %w", err)
	}

	return ctx, nil
}

// RequestBackend request backend by internal http client
func (b *Backend) RequestBackend(ctx *fasthttp.RequestCtx, url string) (err error) {
	req, err := http.NewRequest(string(ctx.Method()), url, bytes.NewBuffer(ctx.PostBody()))
	if err != nil {
		return fmt.Errorf("prepare backend request: %w", err)
	}

	req.Header.Add("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("send backend request: %w", err)
	}

	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read backend response: %w", err)
	}
	ctx.SetBody(body)
	ctx.SetStatusCode(resp.StatusCode)
	return nil
}
