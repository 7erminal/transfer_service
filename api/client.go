package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/astaxie/beego/httplib"
	"github.com/beego/beego/v2/core/logs"

	"transfer_service/observability"
)

type Client struct {
	Request *Request
	Type_   string
	// Context, when set, is used to build the outbound request. Callers should
	// pass a bounded, detached context (see observability.OutboundContext).
	Context context.Context
	// Timeout bounds the connect and read/write phases of the outbound call.
	Timeout time.Duration
}

func (c *Client) SendRequest() (*http.Response, error) {
	// TODO: BaseURLとPathのvalidation
	fullURL := c.Request.BaseURL + c.Request.Path

	// Log only the destination host: the full URL/path and query values are not
	// logged because they can carry account identifiers.
	host := ""
	if u, err := url.Parse(fullURL); err == nil {
		host = u.Host
	}
	logs.Info("outbound request host: %s", host)

	var beegoRequest *httplib.BeegoHTTPRequest
	if c.Context != nil {
		beegoRequest = httplib.NewBeegoRequestWithCtx(c.Context, fullURL, c.Request.Method.String())
	} else {
		beegoRequest = httplib.NewBeegoRequest(fullURL, c.Request.Method.String())
	}
	if c.Timeout > 0 {
		beegoRequest.SetTimeout(c.Timeout, c.Timeout)
	}

	// Forward trace IDs only to hosts on the internal allowlist. Third parties
	// such as Hubtel never receive them.
	observability.ForwardTraceIDs(c.Request.HeaderField, c.Context, host)

	for key, value := range c.Request.HeaderField {
		beegoRequest.Header(key, value)
	}
	for key, value := range c.Request.FileField {
		logs.Info("file field seen: %s", key)
		fileInfo, err := os.Stat(value)
		if err != nil {
			logs.Error("error accessing file: %v", err)
			value = ""
		} else {
			logs.Info("file size: %d", fileInfo.Size())
		}
		beegoRequest.PostFile(key, value)
	}
	if c.Type_ == "params" {
		for key, value := range c.Request.Params {
			beegoRequest.Param(key, value)
		}

		// logs.Info("Request to third party is ", string(beegoRequest.Param))
	} else if c.Type_ == "body" {
		reqText := []byte{}
		logs.Info("request type is body")
		if c.Request.InterfaceParams == nil {
			logs.Info("interface params are nil")
			beegoRequest.JSONBody(c.Request.Params)

			reqText, _ = json.Marshal(c.Request.Params)
		} else {
			logs.Info("interface params are not nil")
			beegoRequest.JSONBody(c.Request.InterfaceParams)

			reqText, _ = json.Marshal(c.Request.InterfaceParams)
		}

		// Log the body size only: the body itself can carry account numbers.
		logs.Info("outbound request body bytes: %d", len(reqText))
	}

	res, err := beegoRequest.Response()
	if err != nil {
		return nil, err
	}
	return res, nil
}
