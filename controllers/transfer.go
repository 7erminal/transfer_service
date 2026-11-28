package controllers

import (
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	apiservices "transfer_service/controllers/api_services"
	"transfer_service/models"
	"transfer_service/observability"
	"transfer_service/structs/requests"
	"transfer_service/structs/responses"

	beego "github.com/beego/beego/v2/server/web"
	gctrace "github.com/msys/go-common/trace"
)

// TransferController operations for Transfer
type TransferController struct {
	beego.Controller
}

// URLMapping ...
func (c *TransferController) URLMapping() {
	c.Mapping("Post", c.Post)
	c.Mapping("GetOne", c.GetOne)
	c.Mapping("GetAll", c.GetAll)
	c.Mapping("Put", c.Put)
	c.Mapping("Delete", c.Delete)
	c.Mapping("TransferCommission", c.TransferCommission)
}

// Post ...
// @Title Create
// @Description create Transfer
// @Param	body	body 	requests.TransferRequest	true 	"body for Transfer content"
// @Success 201 {object} models.Transfer
// @Failure 403 body is empty
// @router / [post]
func (c *TransferController) Post() {
	var v requests.TransferRequest
	json.Unmarshal(c.Ctx.Input.RequestBody, &v)
	responseCode := 401
	responseMessage := "Error processing request"
	result := models.Trx_transactions{}

	ctx := c.Ctx.Request.Context()
	log := gctrace.Logger(ctx, "transfer_service")
	readCtx, cancelRead := observability.DBReadContext(ctx)
	defer cancelRead()
	writeCtx, cancelWrite := observability.DBWriteContext(ctx)
	defer cancelWrite()

	log.Info("transfer create request received")

	if service, err := models.GetServicesByCode(readCtx, v.ServiceCode); err == nil {
		if status, err := models.GetStatusByName(readCtx, v.Status); err == nil {
			// Generate a unique transaction ID (you can customize this as needed)
			transactionId := "TXN" + strconv.FormatInt(time.Now().UnixMilli(), 10) + "." + v.RequestId

			transactionByInt, _ := strconv.Atoi(v.TransactionBy)
			trx_transaction := models.Trx_transactions{
				TransactionId:          transactionId,
				Amount:                 v.Amount,
				TotalDebitAmount:       v.TotalDebitAmount,
				Charge:                 v.Charge,
				Commission:             v.Commission,
				SenderAccountNumber:    v.SenderAccountNumber,
				RecipientAccountNumber: v.RecipientAccountNumber,
				TransferCode:           v.TransferCode,
				ResponseCode:           "",
				ResponseMessage:        "",
				CreatedBy:              transactionByInt,
				ModifiedBy:             transactionByInt,
				Active:                 1,
				Status:                 status,
				Service:                service,
				DateCreated:            time.Now(),
				DateModified:           time.Now(),
			}

			if _, err := models.AddTrx_transactions(writeCtx, &trx_transaction); err == nil {
				trx_details_id := "TRXDTL" + strconv.FormatInt(time.Now().UnixMilli(), 10) + "." + v.RequestId
				trx_transactionDetails := models.Trx_transaction_details{
					Trx_transactionDetailsId: trx_details_id,
					TransactionDescription:   v.Description,
					TransactionId:            &trx_transaction,
					Amount:                   v.Amount,
					Charge:                   v.Charge,
					Commission:               v.Commission,
					Sender:                   v.SenderAccountNumber,
					Recipient:                v.RecipientAccountNumber,
					Status:                   status,
					ResponseCode:             "",
					RecipientName:            v.RecipientName,
					DateCreated:              time.Now(),
					DateModified:             time.Now(),
					CreatedBy:                1,
					ModifiedBy:               1,
					Active:                   1,
				}

				responseCode = 200
				responseMessage = "Transfer created successfully"
				result = trx_transaction

				if _, err := models.AddTrx_transaction_details(writeCtx, &trx_transactionDetails); err == nil {
					// Successfully added transaction details
					log.Info("transaction details added")
					responseMessage = "Transaction processed successfully"
				} else {
					// Handle error adding transaction details
					mark(ctx, "transfer_details_create_failed", "error")
					log.Error("error adding transaction details", slogErrorType(err)...)
					responseMessage = "Transfer partially processed: " + err.Error()
				}

				// Send commission to commission wallet
			} else {
				mark(ctx, "transfer_create_failed", "error")
				log.Error("error creating transfer", slogErrorType(err)...)
				responseCode = 500
				responseMessage = "Error creating transfer: " + err.Error()
			}
		} else {
			mark(ctx, "status_not_found", "not_found")
			log.Error("status not found", slogErrorType(err)...)
			responseCode = 404
			responseMessage = "Status not found: " + err.Error()
		}
	} else {
		mark(ctx, "service_not_found", "not_found")
		log.Error("service not found", slogErrorType(err)...)
		responseCode = 404
		responseMessage = "Service not found: " + err.Error()
	}

	resp := responses.TransferResponseDTO{
		StatusCode: responseCode,
		Result:     &result,
		StatusDesc: responseMessage,
	}

	c.Data["json"] = resp
	c.ServeJSON()
}

// TransferCommission ...
// @Title Transfer Commission
// @Description Transfer Commission
// @Param	body	body 	requests.TransferCommissionRequest	true 	"body for Transfer content"
// @Success 201 {object} models.Transfer
// @Failure 403 body is empty
// @router /transfer-commission/ [post]
func (c *TransferController) TransferCommission() {
	var v requests.TransferCommissionRequest
	json.Unmarshal(c.Ctx.Input.RequestBody, &v)
	responseCode := 401
	responseMessage := "Error processing request"
	result := models.Trx_transactions{}

	ctx := c.Ctx.Request.Context()
	log := gctrace.Logger(ctx, "transfer_service")
	readCtx, cancelRead := observability.DBReadContext(ctx)
	defer cancelRead()
	writeCtx, cancelWrite := observability.DBWriteContext(ctx)
	defer cancelWrite()

	if status, err := models.GetStatusByName(readCtx, v.Status); err == nil {
		// Generate a unique transaction ID (you can customize this as needed)
		if trx_transaction, err := models.GetTrx_transactionsById(readCtx, v.TransactionId); err == nil {
			trx_transaction.Commission = v.Commission

			if err := models.UpdateTrx_transactionsById(writeCtx, trx_transaction); err == nil {
				trx_details_id := "TRXDTL" + strconv.FormatInt(time.Now().UnixMilli(), 10) + "." + v.RequestId
				trx_transactionDetails := models.Trx_transaction_details{
					Trx_transactionDetailsId: trx_details_id,
					TransactionDescription:   "Commission Transfer for Transaction ID " + v.TransactionId,
					TransactionId:            trx_transaction,
					Amount:                   v.Amount,
					Charge:                   v.Charge,
					Commission:               v.Commission,
					Sender:                   v.SenderAccountNumber,
					Recipient:                v.RecipientAccountNumber,
					Status:                   status,
					ResponseCode:             "",
					RecipientName:            "Commission Wallet",
					DateCreated:              time.Now(),
					DateModified:             time.Now(),
					CreatedBy:                1,
					ModifiedBy:               1,
					Active:                   1,
				}

				if _, err := models.AddTrx_transaction_details(writeCtx, &trx_transactionDetails); err == nil {
					// Successfully added transaction details
					log.Info("commission transaction details added")

					if callbackUrl, err := models.GetApplication_propertyByCode(readCtx, "HUBTEL_TRANSFER_TO_ACCOUNT_CALLBACK_URL"); err == nil {
						req := requests.TransferApiRequest{
							ClientRefernce:           trx_transaction.TransactionId,
							Amount:                   v.Amount,
							Description:              v.Description,
							DestinationAccountNumber: v.RecipientAccountNumber,
							CallbackUrl:              callbackUrl.PropertyValue,
						}
						outCtx, cancelOut := observability.OutboundContext(ctx)
						defer cancelOut()
						if resp, err := apiservices.HubtelTransferToAccount(outCtx, req); err == nil {
							log.Info("commission transferred to commission wallet")

							responseCode = 200
							responseMessage = "Commission transferred successfully"
							result = *trx_transaction
						} else {
							// Handle error transferring commission
							mark(ctx, "commission_transfer_failed", "outbound_error")
							log.Error("error transferring commission to commission wallet", slogErrorType(err)...)
						}

					} else {
						// Handle error transferring commission
						mark(ctx, "callback_url_missing", "error")
						responseCode = 500
						responseMessage = "Error transferring commission: " + err.Error()
						log.Error("error transferring commission to commission wallet", slogErrorType(err)...)
					}
				} else {
					// Handle error adding transaction details
					mark(ctx, "commission_details_create_failed", "error")
					responseCode = 500
					responseMessage = "Error transferring commission: " + err.Error()
					log.Error("error adding commission transaction details", slogErrorType(err)...)
				}
			} else {
				mark(ctx, "transfer_update_failed", "error")
				responseCode = 500
				responseMessage = "Error updating transfer: " + err.Error()
			}
		} else {
			mark(ctx, "transaction_not_found", "not_found")
			log.Error("transaction not found", slogErrorType(err)...)
			responseCode = 404
			responseMessage = "Transaction not found: " + err.Error()
		}
	}

	resp := responses.TransferResponseDTO{
		StatusCode: responseCode,
		Result:     &result,
		StatusDesc: responseMessage,
	}

	c.Data["json"] = resp
	c.ServeJSON()
}

// slogErrorType returns structured, PII-safe error attributes for logging. The
// raw error message is deliberately not logged because outbound/DB errors can
// carry request bodies, URLs, or account identifiers.
func slogErrorType(err error) []any {
	outcome, errType := gctrace.ClassifyError(err)
	return []any{
		slog.String("outcome", outcome),
		slog.String("error_type", errType),
	}
}

// GetOne ...
// @Title GetOne
// @Description get Transfer by id
// @Param	id	path 	string	true 	"The key for staticblock"
// @Success 200 {object} models.Transfer
// @Failure 403 :id is empty
// @router /:id [get]
func (c *TransferController) GetOne() {

}

// GetAll ...
// @Title GetAll
// @Description get Transfer
// @Param	query	query	string	false	"Filter. e.g. col1:v1,col2:v2 ..."
// @Param	fields	query	string	false	"Fields returned. e.g. col1,col2 ..."
// @Param	sortby	query	string	false	"Sorted-by fields. e.g. col1,col2 ..."
// @Param	order	query	string	false	"Order corresponding to each sortby field, if single value, apply to all sortby fields. e.g. desc,asc ..."
// @Param	limit	query	string	false	"Limit the size of result set. Must be an integer"
// @Param	offset	query	string	false	"Start position of result set. Must be an integer"
// @Success 200 {object} models.Transfer
// @Failure 403
// @router /transactions [get]
func (c *TransferController) GetAll() {
	var fields []string
	var sortby []string
	var order []string
	var query = make(map[string]string)
	var limit int64 = 100
	var offset int64

	statusCode := 400
	statusDesc := "Bad Request"
	transactions := []models.Trx_transactions{}

	ctx := c.Ctx.Request.Context()
	log := gctrace.Logger(ctx, "transfer_service")
	readCtx, cancelRead := observability.DBReadContext(ctx)
	defer cancelRead()

	// fields: col1,col2,entity.col3
	if v := c.GetString("fields"); v != "" {
		fields = strings.Split(v, ",")
	}
	// limit: 10 (default is 10)
	if v, err := c.GetInt64("limit"); err == nil {
		limit = v
	}
	// offset: 0 (default is 0)
	if v, err := c.GetInt64("offset"); err == nil {
		offset = v
	}
	// sortby: col1,col2
	if v := c.GetString("sortby"); v != "" {
		sortby = strings.Split(v, ",")
	}
	// order: desc,asc
	if v := c.GetString("order"); v != "" {
		order = strings.Split(v, ",")
	}
	// query: k:v,k:v
	if v := c.GetString("query"); v != "" {
		for _, cond := range strings.Split(v, ",") {
			kv := strings.SplitN(cond, ":", 2)
			if len(kv) != 2 {
				c.Data["json"] = errors.New("Error: invalid query key/value pair")
				c.ServeJSON()
				return
			}
			k, v := kv[0], kv[1]
			query[k] = v
		}
	}

	l, err := models.GetAllTrx_transactions(readCtx, query, fields, sortby, order, offset, limit)
	if err != nil {
		mark(ctx, "transactions_fetch_failed", "error")
		log.Error("error fetching transactions", slogErrorType(err)...)
		statusCode = 404
		statusDesc = "Not Found: " + err.Error()
	} else {
		for _, trxs := range l {
			m := trxs.(models.Trx_transactions)

			transactions = append(transactions, m)
		}

		statusCode = 200
		statusDesc = "OK"
	}

	resp := responses.TransactionsResponseDTO{
		StatusCode: statusCode,
		StatusDesc: statusDesc,
		Result:     &transactions,
	}
	c.Data["json"] = resp
	c.ServeJSON()
}

// Put ...
// @Title Put
// @Description update the Transfer
// @Param	id	path 	string	true 	"The id you want to update"
// @Param	body	body 	models.Transfer	true 	"body for Transfer content"
// @Success 200 {object} models.Transfer
// @Failure 403 :id is not int
// @router /:id [put]
func (c *TransferController) Put() {

}

// Delete ...
// @Title Delete
// @Description delete the Transfer
// @Param	id	path 	string	true 	"The id you want to delete"
// @Success 200 {string} delete success!
// @Failure 403 id is empty
// @router /:id [delete]
func (c *TransferController) Delete() {

}
