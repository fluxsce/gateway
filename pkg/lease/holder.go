package lease

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// holderRecord 写入租约值的持有者记录。整串参与比对，续期不改写，Since 因此保持首次抢到的时刻。
type holderRecord struct {
	NodeID string `json:"nodeId"`
	Since  int64  `json:"since"`
	Token  string `json:"token"`
}

func encodeHolder(nodeID string, since time.Time, token string) (string, error) {
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" {
		nodeID = "unknown"
	}
	if token == "" {
		return "", errEmptyToken
	}
	raw, err := json.Marshal(holderRecord{
		NodeID: nodeID,
		Since:  since.UnixMilli(),
		Token:  token,
	})
	if err != nil {
		return "", fmt.Errorf("编码租约持有者失败: %w", err)
	}
	return string(raw), nil
}

func decodeHolder(raw string, now time.Time) (Holder, error) {
	var rec holderRecord
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		return Holder{}, fmt.Errorf("租约持有者信息无法解析: %w", err)
	}
	if strings.TrimSpace(rec.NodeID) == "" || rec.Since <= 0 || rec.Token == "" {
		return Holder{}, fmt.Errorf("租约持有者信息不完整")
	}
	since := time.UnixMilli(rec.Since)
	return Holder{
		NodeID:  rec.NodeID,
		Since:   since,
		Elapsed: now.Sub(since),
	}, nil
}
