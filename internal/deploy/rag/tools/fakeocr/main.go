// Command fakeocr 是测试用的假 OCR 框提供者：忽略 stdin 图片，输出固定表格词框 JSON。
// 用于验证 NEXRAG_OCR_BOX_CMD 的扫描页版面还原。
package main

import (
	"encoding/json"
	"os"
)

type word struct {
	Text string  `json:"text"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
}

func main() {
	resp := map[string]any{
		"width": 400, "height": 240,
		"words": []word{
			{"Name", 40, 40, 40, 20}, {"Age", 140, 40, 30, 20}, {"City", 220, 40, 35, 20},
			{"Alice", 40, 90, 40, 20}, {"30", 140, 90, 20, 20}, {"Beijing", 220, 90, 60, 20},
			{"Bob", 40, 140, 30, 20}, {"25", 140, 140, 20, 20}, {"Shanghai", 220, 140, 70, 20},
			{"Carol", 40, 190, 45, 20}, {"40", 140, 190, 20, 20}, {"Shenzhen", 220, 190, 70, 20},
		},
	}
	_ = json.NewEncoder(os.Stdout).Encode(resp)
}
