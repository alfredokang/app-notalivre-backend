package server_test

import (
	"database/sql"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/alfredokang/app-notalivre-backend/pkg/certificate"
	"github.com/alfredokang/app-notalivre-backend/pkg/nfe/nfetest"
)

func signedXML(t *testing.T, db *sql.DB, key string) []byte {
	t.Helper()
	var signed []byte
	if err := db.QueryRow(`SELECT signed_xml FROM invoice_invoices WHERE access_key = $1`, key).Scan(&signed); err != nil {
		t.Fatal(err)
	}
	return signed
}

// A compra de produtor rural não contribuinte sai numa NF-e de entrada emitida pelo próprio
// comprador, com o crédito presumido de IBS e CBS (cCredPres 01).
func TestNotaDeEntradaComCreditoPresumido(t *testing.T) {
	db := openIntegrationDB(t)
	f := &fakeSefaz{}
	h := newServerWithSefaz(t, db, f)
	issuerID := setupEmitter(t, h)

	// Percentuais de exemplo do teste; os oficiais vêm do ato conjunto e vão no perfil.
	if rec, out := do(t, h, http.MethodPut, "/v1/admin/tax-profiles/compra-produtor", adminToken, map[string]any{
		"name": "Compra de produtor rural", "rules": map[string]any{"cfop_internal": "1102", "cfop_interstate": "2102",
			"icms": map[string]any{"code": "41"}, "pis": map[string]any{"cst": "70"}, "cofins": map[string]any{"cst": "70"},
			"ibs_cbs": map[string]any{"cst": "410", "class_trib": "410999", "no_tax": true,
				"presumed_credit": map[string]any{"code": "01", "ibs_rate": "2", "cbs_rate": "3"}}}}); rec.Code != http.StatusOK {
		t.Fatalf("perfil de compra: %d %v", rec.Code, out)
	}
	body := issueBody(issuerID, "09011110")
	body["operation"] = "entry"
	body["nature_of_operation"] = "COMPRA DE PRODUTOR RURAL"
	body["recipient"] = map[string]any{"cpf": "123.456.789-09", "name": "PRODUTOR RURAL", "ie_indicator": 9,
		"address": map[string]any{"street": "ESTRADA DO CAFE", "number": "KM 5", "district": "ZONA RURAL",
			"city_code": "3550308", "city_name": "SAO PAULO", "uf": "SP", "zip_code": "01001000"}}
	body["items"] = []map[string]any{{"code": "CAFE-CRU", "description": "CAFE CRU EM GRAOS", "ncm": "09011110",
		"unit": "KG", "quantity": "100", "unit_price": "10", "tax_profile": "compra-produtor"}}
	body["payments"] = []map[string]any{{"method": "90", "amount": "0"}}

	rec, inv := issue(t, h, "compra-1", body)
	if rec.Code != http.StatusCreated || inv["status"] != "authorized" {
		t.Fatalf("nota de entrada: %d %v", rec.Code, inv)
	}
	signed := string(signedXML(t, db, inv["access_key"].(string)))
	for _, want := range []string{"<tpNF>0</tpNF>", "<CFOP>1102</CFOP>", "<cCredPres>01</cCredPres>",
		"<vBCCredPres>1000.00</vBCCredPres>", "<gIBSCredPres><pCredPres>2.0000</pCredPres><vCredPres>20.00</vCredPres></gIBSCredPres>",
		"<gCBSCredPres><pCredPres>3.0000</pCredPres><vCredPres>30.00</vCredPres></gCBSCredPres>"} {
		if !strings.Contains(signed, want) {
			t.Errorf("XML sem %s", want)
		}
	}
	nfetest.MustValidateXSD(t, []byte(signed))

	// O perfil de compra numa nota de saída é recusado antes de reservar número: a SEFAZ
	// rejeitaria o CFOP 1102 com tpNF 1.
	body["operation"] = "exit"
	if rec, out := issue(t, h, "compra-2", body); rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(out["error"].(string), "CFOP 1102") {
		t.Errorf("CFOP de entrada em nota de saída: %d %v", rec.Code, out)
	}
	body["operation"] = "devolucao"
	if rec, _ := issue(t, h, "compra-3", body); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("operation desconhecida: %d", rec.Code)
	}
}

// O Simples com sublimite excedido (CRT 2) informa o ICMS por CST, como o regime normal.
func TestCRT2InformaCST(t *testing.T) {
	db := openIntegrationDB(t)
	f := &fakeSefaz{}
	h := newServerWithSefaz(t, db, f)
	setupEmitter(t, h) // cria o perfil venda-sp (CST 00)

	rec, issuer := do(t, h, http.MethodPost, "/v1/admin/issuers", adminToken, map[string]any{
		"cnpj": "11222333000262", "legal_name": "CAFE EXEMPLO FILIAL LTDA", "tax_regime": 2, "state_registration": "123456789111",
		"address": map[string]any{"street": "RUA DAS FLORES", "number": "200", "district": "CENTRO",
			"city_code": "3550308", "city_name": "SAO PAULO", "uf": "SP", "zip_code": "01001000"}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("emitente CRT 2: %d %v", rec.Code, issuer)
	}
	id := issuer["id"].(string)
	pfx, _ := certificate.TestPFX("CAFE EXEMPLO FILIAL LTDA", "11222333000262", "s", time.Now().Add(365*24*time.Hour))
	if rec, out := do(t, h, http.MethodPut, "/v1/admin/issuers/"+id+"/certificate", adminToken,
		map[string]any{"pfx_base64": base64.StdEncoding.EncodeToString(pfx), "password": "s"}); rec.Code != http.StatusOK {
		t.Fatalf("certificado: %d %v", rec.Code, out)
	}

	rec, inv := issue(t, h, "crt2-1", issueBody(id, "09012100"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("emissão com CRT 2 e CST 00: %d %v", rec.Code, inv)
	}
	signed := string(signedXML(t, db, inv["access_key"].(string)))
	if !strings.Contains(signed, "<CRT>2</CRT>") || !strings.Contains(signed, "<ICMS00>") {
		t.Errorf("CRT 2 deveria sair com CST: %.400s", signed)
	}
}
