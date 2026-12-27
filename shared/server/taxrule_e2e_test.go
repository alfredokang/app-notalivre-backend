package server_test

import (
	"net/http"
	"testing"

	"github.com/alfredokang/app-notalivre-backend/shared/config"
)

func TestMotorTributario(t *testing.T) {
	db := openIntegrationDB(t)
	config.Env.AdminToken = adminToken
	h := newHandler(t, db)

	profile := map[string]any{
		"name": "Venda de café em SP",
		"rules": map[string]any{
			"cfop_internal": "5102", "cfop_interstate": "6102",
			"icms":                       map[string]any{"code": "00", "rate": "18"},
			"pis":                        map[string]any{"cst": "01", "rate": "1.65"},
			"cofins":                     map[string]any{"cst": "01", "rate": "7.6"},
			"ibs_cbs":                    map[string]any{"cst": "000", "class_trib": "000001"},
			"exclude_icms_from_pis_base": true,
		},
	}
	if rec, out := do(t, h, http.MethodPut, "/v1/admin/tax-profiles/venda-cafe-sp", adminToken, profile); rec.Code != http.StatusOK {
		t.Fatalf("perfil: %d %v", rec.Code, out)
	}
	bad := map[string]any{"name": "ST", "rules": map[string]any{"cfop_internal": "5405", "cfop_interstate": "6405",
		"icms": map[string]any{"code": "10"}, "pis": map[string]any{"cst": "01"}, "cofins": map[string]any{"cst": "01"}}}
	if rec, _ := do(t, h, http.MethodPut, "/v1/admin/tax-profiles/st", adminToken, bad); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("CST que o motor não calcula: %d", rec.Code)
	}

	simulate := func(date string) (int, map[string]any) {
		rec, out := do(t, h, http.MethodPost, "/v1/admin/tax/simulate", adminToken, map[string]any{
			"date": date, "uf": "SP", "city_code": "3550308",
			"items": []map[string]any{{"profile": "venda-cafe-sp", "quantity": "3", "unit_price": "33.33"}},
		})
		return rec.Code, out
	}
	code, sim := simulate("2026-11-08")
	if code != http.StatusOK {
		t.Fatalf("simulação: %d %v", code, sim)
	}
	totals := sim["totals"].(map[string]any)
	// Os mesmos números do pkg/tax: ICMS 18,00, PIS 1,35, COFINS 6,23, CBS 0,67, IBS 0,07.
	want := map[string]string{"v_prod": "99.99", "v_icms": "18.00", "v_pis": "1.35", "v_cofins": "6.23",
		"v_nf": "99.99", "v_cbs": "0.67", "v_ibs": "0.07", "v_nf_tot": "100.73"}
	for k, v := range want {
		if totals[k] != v {
			t.Errorf("%s = %v, esperava %s", k, totals[k], v)
		}
	}

	// 2027 vem semeado (Resolução do Senado 61/2026): CBS 10,4%, IBS 0,05% + 0,05%, e a fase
	// de janeiro já sem PIS/COFINS e ainda sem IS.
	code, sim = simulate("2027-01-15")
	if code != http.StatusOK {
		t.Fatalf("simulação 2027: %d %v", code, sim)
	}
	rates := sim["rates"].(map[string]any)
	if rates["cbs"] != "10.4000" || rates["ibs_mun"] != "0.0500" || rates["pis_cofins_extinct"] != true || rates["selective_tax"] != false {
		t.Errorf("alíquotas e fase de 2027: %v", rates)
	}
	// Sem PIS/COFINS a base do IBS/CBS é 99,99 − 18,00 = 81,99: CBS 8,52696 → 8,53.
	totals = sim["totals"].(map[string]any)
	for k, v := range map[string]string{"v_pis": "0.00", "v_cofins": "0.00", "v_cbs": "8.53", "v_ibs": "0.08"} {
		if totals[k] != v {
			t.Errorf("2027 %s = %v, esperava %s", k, totals[k], v)
		}
	}
	if _, ok := sim["items"].([]any)[0].(map[string]any)["pis"]; ok {
		t.Errorf("PIS extinto ainda no item: %v", sim["items"])
	}

	// Imposto Seletivo a partir de 02/02/2027, e entrando na base do IBS/CBS.
	vehicle := map[string]any{"name": "Venda de automóvel", "rules": map[string]any{
		"cfop_internal": "5101", "cfop_interstate": "6101",
		"icms": map[string]any{"code": "00", "rate": "18"}, "pis": map[string]any{"cst": "01", "rate": "1.65"},
		"cofins": map[string]any{"cst": "01", "rate": "7.6"}, "ibs_cbs": map[string]any{"cst": "000", "class_trib": "000001"},
		"is": map[string]any{"cst": "000", "class_trib": "000001", "rate": "6.3"},
	}}
	if rec, out := do(t, h, http.MethodPut, "/v1/admin/tax-profiles/venda-veiculo", adminToken, vehicle); rec.Code != http.StatusOK {
		t.Fatalf("perfil com IS: %d %v", rec.Code, out)
	}
	rec, sim := do(t, h, http.MethodPost, "/v1/admin/tax/simulate", adminToken, map[string]any{
		"date": "2027-03-01", "uf": "SP", "city_code": "3550308",
		"items": []map[string]any{{"profile": "venda-veiculo", "quantity": "1", "unit_price": "100000"}},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("simulação com IS: %d %v", rec.Code, sim)
	}
	// ICMS 18.000; base do IS 82.000 → IS 5.166,00; base do IBS/CBS 87.166 → CBS 9.065,264 → 9.065,26.
	totals = sim["totals"].(map[string]any)
	if totals["v_is"] != "5166.00" || totals["v_cbs"] != "9065.26" {
		t.Errorf("IS em 2027: %v", totals)
	}

	// O calendário inteiro (2026–2033) vem semeado, e fases não se sobrepõem.
	rec, out := do(t, h, http.MethodGet, "/v1/admin/tax-phases?limit=20", adminToken, nil)
	if rec.Code != http.StatusOK || len(out["data"].([]any)) != 8 {
		t.Errorf("fases: %d %v", rec.Code, out)
	}
	if rec, _ := do(t, h, http.MethodPost, "/v1/admin/tax-phases", adminToken, map[string]any{
		"valid_from": "2030-06-01", "icms_reduction": "25", "pis_cofins_extinct": true, "source": "teste"}); rec.Code != http.StatusConflict {
		t.Errorf("fase sobreposta: %d", rec.Code)
	}

	// A CBS de 2028 depende da próxima resolução do Senado: a resposta diz isso, não inventa.
	if code, out := simulate("2028-03-01"); code != http.StatusUnprocessableEntity || out["code"] != "TAX_RATE_MISSING" {
		t.Errorf("sem alíquota em 2028: %d %v", code, out)
	}

	// Sobrepor 2026 é recusado pelo banco.
	rec, _ = do(t, h, http.MethodPost, "/v1/admin/tax-rates", adminToken, map[string]any{
		"kind": "cbs", "value": "8.8", "valid_from": "2026-12-01", "source": "teste"})
	if rec.Code != http.StatusConflict {
		t.Errorf("sobreposição: %d", rec.Code)
	}

	// Cadastrada a CBS de 2028 (valor de exemplo do teste, não oficial), a simulação passa.
	if rec, out := do(t, h, http.MethodPost, "/v1/admin/tax-rates", adminToken, map[string]any{
		"kind": "cbs", "value": "8.8", "valid_from": "2028-01-01", "valid_to": "2028-12-31", "source": "teste"}); rec.Code != http.StatusCreated {
		t.Fatalf("alíquota 2028: %d %v", rec.Code, out)
	}
	if code, out := simulate("2028-03-01"); code != http.StatusOK || out["rates"].(map[string]any)["cbs"] != "8.8000" {
		t.Errorf("simulação 2028: %d %v", code, out)
	}
}
