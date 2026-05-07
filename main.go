package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
)

func main() {
	// Accept the RFQ JSON from a file argument or from stdin.
	var data []byte
	var err error

	switch len(os.Args) {
	case 1:
		data, err = io.ReadAll(os.Stdin)
		if err != nil {
			log.Fatalf("error reading stdin: %v", err)
		}
	default:
		data, err = os.ReadFile(os.Args[1])
		if err != nil {
			log.Fatalf("error reading file %q: %v", os.Args[1], err)
		}
	}

	var rfq RFQ
	if err = json.Unmarshal(data, &rfq); err != nil {
		log.Fatalf("invalid RFQ JSON: %v", err)
	}

	if rfq.ProductType != "FCN" {
		log.Fatalf("unsupported product_type %q — only \"FCN\" is supported", rfq.ProductType)
	}

	// Build dummy market data keyed by the underlyings in the RFQ.
	tickers := make([]string, len(rfq.Underlyings))
	for i, u := range rfq.Underlyings {
		tickers[i] = u.Ticker
	}
	md := GetDummyMarketData(tickers)

	result := PriceFCN(rfq, md)

	out, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		log.Fatalf("error encoding result: %v", err)
	}
	fmt.Println(string(out))
}
