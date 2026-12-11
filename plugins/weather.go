package plugins

import (
	"agent/tool"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

type Weather struct{}

type WeatherArgs struct {
	City string `json:"city"`
}

type wttrResponse struct {
	CurrentCondition []struct {
		TempC            string `json:"temp_C"`
		FeelsLikeC       string `json:"FeelsLikeC"`
		Humidity         string `json:"humidity"`
		WeatherDesc      []struct {
			Value string `json:"value"`
		} `json:"weatherDesc"`
		WindSpeedKmph    string `json:"windspeedKmph"`
		WindDir16Point   string `json:"winddir16Point"`
		Visibility       string `json:"visibility"`
		Pressure         string `json:"pressure"`
		ObservationTime  string `json:"observation_time"`
	} `json:"current_condition"`
	NearestArea []struct {
		AreaName []struct {
			Value string `json:"value"`
		} `json:"areaName"`
		Country []struct {
			Value string `json:"value"`
		} `json:"country"`
		Region []struct {
			Value string `json:"value"`
		} `json:"region"`
	} `json:"nearest_area"`
	Weather []struct {
		Date        string `json:"date"`
		MaxtempC    string `json:"maxtempC"`
		MintempC    string `json:"mintempC"`
		AvgTempC    string `json:"avgtempC"`
	} `json:"weather"`
}

func (w *Weather) Execute(ctx context.Context, argument string) (string, error) {
	var args WeatherArgs
	if err := json.Unmarshal([]byte(argument), &args); err != nil {
		return "", fmt.Errorf("参数解析失败: %w", err)
	}
	if args.City == "" {
		args.City = "Beijing"
	}

	// wttr.in 免 Key API，format=j1 返回 JSON
	apiURL := fmt.Sprintf("https://wttr.in/%s?format=j1&lang=zh", url.PathEscape(args.City))

	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(ctx, "GET", apiURL, nil)
	if err != nil {
		return "", fmt.Errorf("创建请求失败: %w", err)
	}
	req.Header.Set("User-Agent", "GoAgent/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("请求天气API失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("天气API返回状态码: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("读取响应失败: %w", err)
	}

	var wttr wttrResponse
	if err := json.Unmarshal(body, &wttr); err != nil {
		return "", fmt.Errorf("解析天气数据失败: %w", err)
	}

	if len(wttr.CurrentCondition) == 0 {
		return "", fmt.Errorf("未找到城市 '%s' 的天气信息", args.City)
	}

	cc := wttr.CurrentCondition[0]
	desc := ""
	if len(cc.WeatherDesc) > 0 {
		desc = cc.WeatherDesc[0].Value
	}

	area := args.City
	if len(wttr.NearestArea) > 0 && len(wttr.NearestArea[0].AreaName) > 0 {
		area = wttr.NearestArea[0].AreaName[0].Value
	}

	// 构建三日预报
	forecast := ""
	if len(wttr.Weather) > 0 {
		forecast = "\n未来三日预报：\n"
		for _, day := range wttr.Weather {
			forecast += fmt.Sprintf("- %s: %s°C ~ %s°C（平均 %s°C）\n", day.Date, day.MintempC, day.MaxtempC, day.AvgTempC)
		}
	}

	result := fmt.Sprintf(`城市: %s
天气情况: %s
当前温度: %s°C（体感 %s°C）
湿度: %s%%
风速: %s km/h，风向: %s
能见度: %s km
气压: %s hPa
观测时间: %s%s`,
		area, desc, cc.TempC, cc.FeelsLikeC, cc.Humidity,
		cc.WindSpeedKmph, cc.WindDir16Point, cc.Visibility,
		cc.Pressure, cc.ObservationTime, forecast)

	return result, nil
}

func (w *Weather) Definition() tool.ToolDefinition {
	return tool.ToolDefinition{
		Name:        "weather",
		Description: "查询指定城市的实时天气和未来三天天气预报。当用户询问天气、温度、湿度、是否下雨等问题时必须调用此工具。支持城市名称（中英文均可），如北京、Shanghai、Tokyo。",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"city": map[string]any{
					"type":        "string",
					"description": "城市名称，支持中文或英文，如 北京、上海、New York",
				},
			},
			"required": []string{"city"},
		},
	}
}
