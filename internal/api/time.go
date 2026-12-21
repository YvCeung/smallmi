package api

import (
	"encoding/json"
	"time"
)

// created_at 已由数据库转换为上海时间。
type creationTime time.Time

func (t creationTime) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Time(t).Format(time.DateTime))
}

func (t *creationTime) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	parsed, err := time.Parse(time.DateTime, value)
	if err != nil {
		return err
	}
	*t = creationTime(parsed)
	return nil
}
