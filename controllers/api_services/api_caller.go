package apiservices

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"

	"transfer_service/api"
	"transfer_service/observability"
	"transfer_service/structs/requests"
	"transfer_service/structs/responses"

	beego "github.com/beego/beego/v2/server/web"
	gctrace "github.com/msys/go-common/trace"
)
// HubtelTransferToAccount sends a transfer-to-account request to Hubtel.
//
// Hubtel is an external third party. Trace headers are NEVER forwarded to it:
// the outbound client only attaches X-Request-Id/X-Trace-Id/X-Session-Id to hosts
// on the INTERNAL_TRACE_HOSTS allowlist. The call runs on a bounded, detached
// context (see observability.OutboundContext), not the request context.
func HubtelTransferToAccount(ctx context.Context, req requests.TransferApiRequest) (responses.TransferApiResponse, error) {
	host, _ := beego.AppConfig.String("hubtelTransferBaseUrl")
	salesId, _ := beego.AppConfig.String("hubtelSalesID")
	authorizationKey, _ := beego.AppConfig.String("authorizationKeySales")

	log := gctrace.Logger(ctx, "transfer_service")
	log.Info("sending hubtel transfer to account request")

	reqText, _ := json.Marshal(req)
	log.Info("hubtel transfer request body bytes", slog.Int("bytes", len(reqText)))

	request := api.NewRequest(
		host,
		"/"+salesId,
		api.POST)
	request.HeaderField["Authorization"] = "Basic " + authorizationKey

	request.InterfaceParams["Description"] = req.Description
	request.InterfaceParams["Amount"] = req.Amount
	request.InterfaceParams["ClientReference"] = req.ClientRefernce
	request.InterfaceParams["DestinationAccountNumber"] = req.DestinationAccountNumber
	request.InterfaceParams["PrimaryCallbackUrl"] = req.CallbackUrl

	client := api.Client{
		Request: request,
		Type_:   "body",
		Context: ctx,
		Timeout: observability.DefaultOutboundTimeout,
	}
	res, err := client.SendRequest()
	if err != nil {
		outcome, errType := gctrace.ClassifyError(err)
		log.Error("hubtel transfer request failed",
			slog.String("outcome", outcome),
			slog.String("error_type", errType))
		return responses.TransferApiResponse{}, err
	}
	defer res.Body.Close()
	read, err := io.ReadAll(res.Body)
	if err != nil {
		return responses.TransferApiResponse{}, err
	}

	var prettyJSON bytes.Buffer
	if err := json.Indent(&prettyJSON, read, "", "  "); err != nil {
		log.Info("hubtel response could not be parsed", slog.Int("bytes", len(read)))
	} else {
		log.Info("hubtel response received", slog.Int("bytes", prettyJSON.Len()))
	}

	var data responses.TransferApiResponse
	json.Unmarshal(read, &data)
	log.Info("hubtel transfer response handled")

	return data, nil
}
