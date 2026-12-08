package httpguard

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/Laisky/go-chaining"
	glog "github.com/Laisky/go-utils/v7/log"
	"github.com/Laisky/zap"
)

type Audit struct{}

func NewAudit() *Audit {
	return &Audit{}
}

func (a *Audit) Entrypoint(c *chaining.Chain) (interface{}, error) {
	ctx := c.GetVal().(*CtxMeta)
	if Settings.GetBool("dry") {
		return ctx, nil
	}

	go a.PushAuditRecord(map[string]interface{}{
		"username":   ctx.Meta[Username].(string),
		"expires_at": ctx.Meta[ExpiresAt].(time.Time).Format(time.RFC3339Nano),
		"path":       string(ctx.Ctx.Path()),
		"method":     string(ctx.Ctx.Method()),
		"body":       string(ctx.Ctx.PostBody()),
		"@timestamp": time.Now().UTC(),
	})

	return ctx, nil
}

func (a *Audit) PushAuditRecord(data map[string]interface{}) {
	if err := sendAuditRecord(Settings.GetString("audit"), data); err != nil {
		glog.Shared.Error("try to push audit log got error", zap.Error(err))
	}
}

// sendAuditRecord uses standard reflection rather than the legacy JSON helper's
// runtime-specific map iterator, which is incompatible with current Go.
func sendAuditRecord(url string, data map[string]interface{}) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("marshal audit record: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("prepare audit request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("send audit request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read audit response: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("audit endpoint returned HTTP %d", resp.StatusCode)
	}
	var output interface{}
	if err := json.Unmarshal(body, &output); err != nil {
		return fmt.Errorf("decode audit response: %w", err)
	}
	return nil
}
