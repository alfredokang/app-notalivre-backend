package tax_test

import (
	"errors"
	"testing"

	"github.com/alfredokang/app-notalivre-backend/pkg/nfe"
	"github.com/alfredokang/app-notalivre-backend/pkg/nfe/nfetest"
	"github.com/alfredokang/app-notalivre-backend/pkg/tax"
)

// As alíquotas ad rem abaixo são de exemplo do teste, não as oficiais: as oficiais vão no
// perfil do produto, fixadas pelo contador conforme o ato vigente.

// Refinaria: ICMS monofásico próprio (CST 02) e IBS/CBS monofásicos padrão com retenção.
func vendaRefinaria() tax.Profile {
	return tax.Profile{
		CFOPInternal: "5651", CFOPInterstate: "6651",
		ICMS:   tax.ICMSRule{Code: "02", SpecificRate: d("1.47", 4)},
		PIS:    tax.PISCOFINSRule{CST: "04"},
		COFINS: tax.PISCOFINSRule{CST: "04"},
		IBSCBS: &tax.IBSCBSRule{CST: "620", ClassTrib: "620002", Monophasic: &tax.MonophasicRule{
			IBSRate: d("0.05", 4), CBSRate: d("0.9", 4), RetentionIBSRate: d("0.01", 4), RetentionCBSRate: d("0.02", 4)}},
	}
}

// Posto: ICMS e IBS/CBS já cobrados na origem (CST 61 e cClassTrib 620006).
func vendaPosto() tax.Profile {
	return tax.Profile{
		CFOPInternal: "5656", CFOPInterstate: "6656",
		ICMS:   tax.ICMSRule{Code: "61", SpecificRate: d("1.47", 4)},
		PIS:    tax.PISCOFINSRule{CST: "04"},
		COFINS: tax.PISCOFINSRule{CST: "04"},
		IBSCBS: &tax.IBSCBSRule{CST: "620", ClassTrib: "620006", Monophasic: &tax.MonophasicRule{
			IBSRate: d("0.05", 4), CBSRate: d("0.9", 4), ChargedBefore: true}},
	}
}

func TestCombustivelNaRefinaria(t *testing.T) {
	res, err := tax.Compute(item("1000", "3.5"), vendaRefinaria(), rates2027, tax.Context{})
	if err != nil {
		t.Fatal(err)
	}
	icms := res.Imposto.ICMS.ICMS02
	// 1.000 L × R$ 1,47 = 1.470,00 de ICMS monofásico.
	if icms == nil || icms.VICMSMono.String() != "1470.00" || icms.QBCMono.String() != "1000.00" {
		t.Fatalf("ICMS 02: %+v", icms)
	}
	g := res.Imposto.IBSCBS
	if g.GIBSCBS != nil || g.GIBSCBSMono == nil {
		t.Fatalf("monofásico sai em gIBSCBSMono, não em gIBSCBS: %+v", g)
	}
	m := g.GIBSCBSMono
	// Padrão: 1.000 × 0,05 = 50,00 de IBS e × 0,90 = 900,00 de CBS; retenção: 10,00 e 20,00.
	for name, c := range map[string][2]string{
		"vIBSMono":      {m.GIBSMonoAdRem.GMonoPadrao.VIBSMono.String(), "50.00"},
		"vCBSMono":      {m.GCBSMonoAdRem.GMonoPadrao.VCBSMono.String(), "900.00"},
		"vIBSMonoReten": {m.GIBSMonoAdRem.GMonoReten.VIBSMonoReten.String(), "10.00"},
		"vCBSMonoReten": {m.GCBSMonoAdRem.GMonoReten.VCBSMonoReten.String(), "20.00"},
		"vTotIBS":       {m.VTotIBSMonoItem.String(), "60.00"},
		"vTotCBS":       {m.VTotCBSMonoItem.String(), "920.00"},
	} {
		if c[0] != c[1] {
			t.Errorf("%s = %s, esperava %s", name, c[0], c[1])
		}
	}
}

func TestCombustivelNoPosto(t *testing.T) {
	it := item("40", "6.29")
	res, err := tax.Compute(it, vendaPosto(), rates2027, tax.Context{})
	if err != nil {
		t.Fatal(err)
	}
	if v := res.Imposto.ICMS.ICMS61.VICMSMonoRet.String(); v != "58.80" {
		t.Errorf("ICMS 61: %s", v)
	}
	m := res.Imposto.IBSCBS.GIBSCBSMono
	if m.GIBSMonoAdRem.GMonoPadrao != nil || m.GIBSMonoAdRem.GMonoRet.VIBSMonoRet.String() != "2.00" ||
		m.GCBSMonoAdRem.GMonoRet.VCBSMonoRet.String() != "36.00" || m.VTotCBSMonoItem.String() != "0.00" {
		t.Errorf("retido anteriormente: %+v %+v", m.GIBSMonoAdRem, m.GCBSMonoAdRem)
	}
	tot, err := nfe.ComputeTotals([]nfe.Det{{NItem: 1, Prod: nfe.Prod{VProd: res.VProd, IndTot: 1}, Imposto: res.Imposto}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if tot.ICMSTot.VICMSMonoRet.String() != "58.80" || tot.ICMSTot.QBCMonoRet.String() != "40.00" ||
		tot.IBSCBSTot.GMono.VCBSMonoRet.String() != "36.00" {
		t.Errorf("totais do posto: %+v %+v", tot.ICMSTot, tot.IBSCBSTot.GMono)
	}

	p := vendaPosto()
	p.IBSCBS.CST = "000"
	if _, err := tax.Compute(it, p, rates2027, tax.Context{}); !errors.Is(err, tax.ErrInvalidRule) {
		t.Errorf("monofásico fora do CST 620: %v", err)
	}
	p = vendaPosto()
	p.ICMS.SpecificRate = d("0", 4)
	if _, err := tax.Compute(it, p, rates2027, tax.Context{}); !errors.Is(err, tax.ErrInvalidRule) {
		t.Errorf("ICMS monofásico sem alíquota ad rem: %v", err)
	}
}

// NF-e de entrada da compra de produtor rural não contribuinte, com crédito presumido.
func compraProdutorRural(suspensive bool) tax.Profile {
	return tax.Profile{
		CFOPInternal: "1102", CFOPInterstate: "2102",
		ICMS:   tax.ICMSRule{Code: "41"},
		PIS:    tax.PISCOFINSRule{CST: "70"},
		COFINS: tax.PISCOFINSRule{CST: "70"},
		IBSCBS: &tax.IBSCBSRule{CST: "410", ClassTrib: "410999", NoTax: true,
			PresumedCredit: &tax.PresumedCreditRule{Code: "01", IBSRate: d("2", 4), CBSRate: d("3", 4), Suspensive: suspensive}},
	}
}

func TestCreditoPresumido(t *testing.T) {
	res, err := tax.Compute(item("100", "10"), compraProdutorRural(false), rates2027, tax.Context{})
	if err != nil {
		t.Fatal(err)
	}
	c := res.Imposto.IBSCBS.GCredPresOper
	// Base 1.000,00: crédito de IBS 2% = 20,00 e de CBS 3% = 30,00.
	if c == nil || c.CCredPres != "01" || c.VBCCredPres.String() != "1000.00" ||
		c.GIBSCredPres.VCredPres.String() != "20.00" || c.GCBSCredPres.VCredPres.String() != "30.00" {
		t.Fatalf("crédito presumido: %+v", c)
	}
	tot, err := nfe.ComputeTotals([]nfe.Det{{NItem: 1, Prod: nfe.Prod{VProd: res.VProd, IndTot: 1}, Imposto: res.Imposto}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if tot.IBSCBSTot.GIBS.VCredPres.String() != "20.00" || tot.IBSCBSTot.GCBS.VCredPres.String() != "30.00" {
		t.Errorf("totais do crédito: %+v %+v", tot.IBSCBSTot.GIBS, tot.IBSCBSTot.GCBS)
	}

	// Sob condição suspensiva, o valor vai no vCredPresCondSus.
	res, _ = tax.Compute(item("100", "10"), compraProdutorRural(true), rates2027, tax.Context{})
	g := res.Imposto.IBSCBS.GCredPresOper.GCBSCredPres
	if g.VCredPres != nil || g.VCredPresCondSus.String() != "30.00" {
		t.Errorf("condição suspensiva: %+v", g)
	}

	// Hipótese que só dá crédito de CBS (regime automotivo): o grupo do IBS não sai.
	p := compraProdutorRural(false)
	p.IBSCBS.PresumedCredit = &tax.PresumedCreditRule{Code: "05", CBSRate: d("3", 4)}
	res, _ = tax.Compute(item("100", "10"), p, rates2027, tax.Context{})
	if c := res.Imposto.IBSCBS.GCredPresOper; c.GIBSCredPres != nil || c.GCBSCredPres == nil {
		t.Errorf("só CBS: %+v", c)
	}

	p.IBSCBS.PresumedCredit = &tax.PresumedCreditRule{Code: "1", IBSRate: d("2", 4)}
	if _, err := tax.Compute(item("1", "10"), p, rates2027, tax.Context{}); !errors.Is(err, tax.ErrInvalidRule) {
		t.Errorf("cCredPres com 1 dígito: %v", err)
	}
	p.IBSCBS.PresumedCredit = &tax.PresumedCreditRule{Code: "01"}
	if _, err := tax.Compute(item("1", "10"), p, rates2027, tax.Context{}); !errors.Is(err, tax.ErrInvalidRule) {
		t.Errorf("crédito sem percentual: %v", err)
	}
}

// Combustível na refinaria, no posto e a compra com crédito presumido passam no XSD oficial.
func TestCombustivelECreditoPassamNoXSD(t *testing.T) {
	for _, c := range []struct {
		name   string
		p      tax.Profile
		it     tax.Item
		ncm    string
		tpNF   int
		finNFe int
	}{
		{"refinaria", vendaRefinaria(), item("1000", "3.5"), "27101259", 1, 1},
		{"posto", vendaPosto(), item("40", "6.29"), "27101259", 1, 1},
		{"entrada com crédito presumido", compraProdutorRural(false), item("100", "10"), "09011110", 0, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			res, err := tax.Compute(c.it, c.p, rates2027, tax.Context{})
			if err != nil {
				t.Fatal(err)
			}
			items := []nfe.Det{{NItem: 1, Prod: nfe.Prod{
				CProd: "P1", CEAN: "SEM GTIN", XProd: "ITEM", NCM: c.ncm, CFOP: res.CFOP,
				UCom: "L", QCom: c.it.Quantity, VUnCom: c.it.UnitPrice, VProd: res.VProd,
				CEANTrib: "SEM GTIN", UTrib: "L", QTrib: c.it.Quantity, VUnTrib: c.it.UnitPrice, IndTot: 1,
			}, Imposto: res.Imposto}}
			total, err := nfe.ComputeTotals(items, false)
			if err != nil {
				t.Fatal(err)
			}
			ide, id := nfetest.Ide(t, 55, 101)
			ide.TpNF = c.tpNF
			n := &nfe.NFe{InfNFe: nfe.InfNFe{ID: id, Ide: ide, Emit: nfetest.Emit(3),
				Dest: &nfe.Dest{CNPJ: "99888777000166", XNome: "NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL", IndIEDest: 9},
				Det:  items, Total: total, Transp: nfe.Transp{ModFrete: 9},
				Pag: nfe.Pag{DetPag: []nfe.DetPag{{TPag: "90", VPag: decimalZero()}}}}}
			nfetest.MustValidateXSD(t, nfetest.Sign(t, n))
		})
	}
}

func decimalZero() nfe.Dec { return d("0", 2) }
