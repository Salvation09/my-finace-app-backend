package application

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type EastmoneyQuoteProvider struct {
	client *http.Client
}

func NewEastmoneyQuoteProvider() EastmoneyQuoteProvider {
	return EastmoneyQuoteProvider{client: &http.Client{Timeout: 15 * time.Second}}
}

func (p EastmoneyQuoteProvider) Fetch(ctx context.Context, candidate QuoteSyncCandidate) (ExternalQuote, error) {
	switch candidate.Source {
	case QuoteSyncSourceFundNav:
		return p.fetchFundNAV(ctx, assetCodeValue(candidate.Asset.Code))
	case QuoteSyncSourceStockQuote:
		return p.fetchStockQuote(ctx, assetCodeValue(candidate.Asset.Code), candidate.Asset.Market)
	default:
		return ExternalQuote{}, fmt.Errorf("unsupported quote source %s", candidate.Source)
	}
}

func (p EastmoneyQuoteProvider) fetchFundNAV(ctx context.Context, code string) (ExternalQuote, error) {
	values := url.Values{}
	values.Set("fundCode", code)
	values.Set("pageIndex", "1")
	values.Set("pageSize", "1")
	values.Set("startDate", "")
	values.Set("endDate", "")
	endpoint := "https://api.fund.eastmoney.com/f10/lsjz?" + values.Encode()
	body, err := p.get(ctx, endpoint, "https://fundf10.eastmoney.com/")
	if err != nil {
		return ExternalQuote{}, err
	}
	return parseEastmoneyFundNAVResponse(body)
}

func (p EastmoneyQuoteProvider) fetchStockQuote(ctx context.Context, code string, market string) (ExternalQuote, error) {
	values := url.Values{}
	values.Set("secid", eastmoneyStockSecID(code, market))
	values.Set("fields", "f43,f57,f58,f59,f86")
	endpoint := "https://push2delay.eastmoney.com/api/qt/stock/get?" + values.Encode()
	body, err := p.get(ctx, endpoint, "https://quote.eastmoney.com/")
	if err != nil {
		return ExternalQuote{}, err
	}
	return parseEastmoneyStockQuoteResponse(body)
}

func (p EastmoneyQuoteProvider) get(ctx context.Context, endpoint string, referer string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Referer", referer)
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("quote source http %d", resp.StatusCode)
	}
	return body, nil
}

func parseEastmoneyFundNAVResponse(body []byte) (ExternalQuote, error) {
	var payload struct {
		ErrCode int `json:"ErrCode"`
		Data    struct {
			Items []struct {
				QuoteDate string `json:"FSRQ"`
				UnitNAV   string `json:"DWJZ"`
			} `json:"LSJZList"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ExternalQuote{}, err
	}
	if payload.ErrCode != 0 {
		return ExternalQuote{}, fmt.Errorf("fund nav source returned code %d", payload.ErrCode)
	}
	if len(payload.Data.Items) == 0 {
		return ExternalQuote{}, fmt.Errorf("fund nav source returned no data")
	}
	item := payload.Data.Items[0]
	if strings.TrimSpace(item.QuoteDate) == "" || strings.TrimSpace(item.UnitNAV) == "" {
		return ExternalQuote{}, fmt.Errorf("fund nav source returned incomplete data")
	}
	return ExternalQuote{QuoteDate: item.QuoteDate, Price: item.UnitNAV, Source: QuoteSyncSourceFundNav}, nil
}

func parseEastmoneyStockQuoteResponse(body []byte) (ExternalQuote, error) {
	var payload struct {
		Code int `json:"rc"`
		Data struct {
			Price      int64 `json:"f43"`
			Scale      int32 `json:"f59"`
			UpdateTime int64 `json:"f86"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ExternalQuote{}, err
	}
	if payload.Code != 0 {
		return ExternalQuote{}, fmt.Errorf("stock quote source returned code %d", payload.Code)
	}
	if payload.Data.Price <= 0 || payload.Data.UpdateTime <= 0 {
		return ExternalQuote{}, fmt.Errorf("stock quote source returned incomplete data")
	}
	location := time.FixedZone("Asia/Shanghai", 8*60*60)
	quoteDate := time.Unix(payload.Data.UpdateTime, 0).In(location).Format("2006-01-02")
	price := decimal.NewFromInt(payload.Data.Price).Shift(-payload.Data.Scale).StringFixed(8)
	return ExternalQuote{QuoteDate: quoteDate, Price: price, Source: QuoteSyncSourceStockQuote}, nil
}

func eastmoneyStockSecID(code string, market string) string {
	code = strings.TrimSpace(code)
	market = strings.ToLower(strings.TrimSpace(market))
	if market == "sh" || market == "sha" || strings.HasPrefix(code, "6") || strings.HasPrefix(code, "9") {
		return "1." + code
	}
	return "0." + code
}
