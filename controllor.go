package httpguard

import (
	"fmt"

	"github.com/Laisky/go-chaining"
	glog "github.com/Laisky/go-utils/v7/log"
	"github.com/Laisky/zap"
	"github.com/valyala/fasthttp"
)

type CtxMeta struct {
	Ctx  *fasthttp.RequestCtx
	Meta map[string]interface{}
}

type Middleware interface {
	Entrypoint(c *chaining.Chain) (interface{}, error)
}

type Controllor struct {
	middlewares []Middleware
}

func NewController(middlewares ...Middleware) *Controllor {
	return &Controllor{
		middlewares: middlewares,
	}
}

func (co *Controllor) MiddlewareChain(c *chaining.Chain) *chaining.Chain {
	for _, m := range co.middlewares {
		c = c.Next(m.Entrypoint)
	}

	return c
}

func (c *Controllor) Run() (err error) {
	addr := Settings.GetString("addr")
	glog.Shared.Info("listen addr", zap.String("addr", addr))
	if err := fasthttp.ListenAndServe(addr, fasthttp.CompressHandler(getRequestHandler(c))); err != nil {
		return fmt.Errorf("listen for HTTP requests: %w", err)
	}

	return nil
}

func getRequestHandler(co *Controllor) func(ctx *fasthttp.RequestCtx) {
	return func(ctx *fasthttp.RequestCtx) {
		defer func() {
			if err := recover(); err != nil {
				glog.Shared.Error("request handler panicked")
				ctx.Response.SetStatusCode(fasthttp.StatusInternalServerError)
			}
		}()

		c := co.MiddlewareChain(chaining.New(&CtxMeta{
			Ctx:  ctx,
			Meta: map[string]interface{}{},
		}, nil))

		if c.GetError() != nil {
			glog.Shared.Info("controllor got error", zap.Error(c.GetError()))
		}
	}
}
