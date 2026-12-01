package httpguard

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"time"

	"github.com/Laisky/go-chaining"
	utils "github.com/Laisky/go-utils"
	"github.com/Laisky/zap"
	"github.com/pkg/errors"
)

type Audit struct{}

func NewAudit() *Audit {
	return &Audit{}
}

func (a *Audit) Entrypoint(c *chaining.Chain) (interface{}, error) {
	ctx := c.GetVal().(*CtxMeta)
	if utils.Settings.GetBool("dry") {
		return ctx, nil
	}

	go a.PushAuditRecord(map[string]interface{}{
		"username":   ctx.Meta[Username].(string),
		"expires_at": ctx.Meta[ExpiresAt].(time.Time).Format(time.RFC3339Nano),
		"path":       string(ctx.Ctx.Path()),
		"method":     string(ctx.Ctx.Method()),
		"body":       string(ctx.Ctx.PostBody()),
		"@timestamp": utils.UTCNow(),
	})

	return ctx, nil
}

func (a *Audit) PushAuditRecord(data map[string]interface{}) {
	if err := sendAuditRecord(utils.Settings.GetString("audit"), data); err != nil {
		utils.Logger.Error("try to push audit log got error", zap.Error(err))
	}
}

// sendAuditRecord uses standard reflection rather than the legacy JSON helper's
// runtime-specific map iterator, which is incompatible with current Go.
func sendAuditRecord(url string, data map[string]interface{}) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return errors.Wrap(err, "marshal audit record")
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return errors.Wrap(err, "prepare audit request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return errors.Wrap(err, "send audit request")
	}
	defer resp.Body.Close()

	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return errors.Wrap(err, "read audit response")
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("audit endpoint returned HTTP %d", resp.StatusCode)
	}
	var output interface{}
	if err := json.Unmarshal(body, &output); err != nil {
		return errors.Wrap(err, "decode audit response")
	}
	return nil
}
