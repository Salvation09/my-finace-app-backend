package application

import "testing"

func TestParseEastmoneyFundNAVResponse(t *testing.T) {
	body := []byte(`{"Data":{"LSJZList":[{"FSRQ":"2026-06-10","DWJZ":"0.6822","LJJZ":"0.6822","JZZZL":"0.04"}]},"ErrCode":0}`)

	quote, err := parseEastmoneyFundNAVResponse(body)
	if err != nil {
		t.Fatalf("parse fund nav: %v", err)
	}
	if quote.QuoteDate != "2026-06-10" || quote.Price != "0.6822" || quote.Source != QuoteSyncSourceFundNav {
		t.Fatalf("quote = %+v, want 2026-06-10/0.6822/%s", quote, QuoteSyncSourceFundNav)
	}
}

func TestParseEastmoneyStockQuoteResponseScalesPriceAndDate(t *testing.T) {
	body := []byte(`{"rc":0,"data":{"f43":127588,"f59":2,"f57":"600519","f58":"贵州茅台","f86":1781079121}}`)

	quote, err := parseEastmoneyStockQuoteResponse(body)
	if err != nil {
		t.Fatalf("parse stock quote: %v", err)
	}
	if quote.QuoteDate != "2026-06-10" || quote.Price != "1275.88000000" || quote.Source != QuoteSyncSourceStockQuote {
		t.Fatalf("quote = %+v, want 2026-06-10/1275.88000000/%s", quote, QuoteSyncSourceStockQuote)
	}
}

func TestEastmoneyStockSecIDUsesCodeMarket(t *testing.T) {
	cases := map[string]string{
		"002378": "0.002378",
		"300418": "0.300418",
		"688102": "1.688102",
		"600519": "1.600519",
	}
	for code, want := range cases {
		if got := eastmoneyStockSecID(code, "CN"); got != want {
			t.Fatalf("secid for %s = %s, want %s", code, got, want)
		}
	}
}
