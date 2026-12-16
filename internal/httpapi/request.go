package httpapi

import (
	"encoding/json"
	"errors"
	"io"
)

// decodeSingleJSON 将一个 JSON 值解码到 dst，后面只允许有空白字符。
func decodeSingleJSON(decoder *json.Decoder, dst any) error {
	if err := decoder.Decode(dst); err != nil {
		return err
	}

	// 解码器可能已预读后面的内容，必须继续用同一个解码器。
	var extra json.RawMessage
	err := decoder.Decode(&extra)
	switch err {
	case io.EOF:
		return nil // 请求体正常结束。
	case nil:
		return errors.New("request body contains multiple JSON values")
	default:
		return err // 尾部格式错误或读取失败。
	}
}
