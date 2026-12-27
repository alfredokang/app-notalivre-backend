package tax_test

import (
	"errors"
	"testing"

	"github.com/alfredokang/app-notalivre-backend/pkg/nfe"
	"github.com/alfredokang/app-notalivre-backend/pkg/nfe/nfetest"
	"github.com/alfredokang/app-notalivre-backend/pkg/tax"
)

// 2027 depois de 02/02: CBS de 10,4% (10,5% da Resolução do Senado 61/2026 menos 0,1 ponto),
// IBS de teste 0,05% + 0,05%, PIS e COFINS extintos e IS em vigor.
var rates2027 = tax.Rates{CBS: d("10.4", 4), IBSUF: d("0.05", 4), IBSMun: d("0.05", 4),
	Phase: tax.Phase{PISCOFINSExtinct: true, SelectiveTax: true}, Version: "2027"}

// Montadora no regime normal vendendo um automóvel (NCM 87.03), com IS de 6,3%.
func vendaVeiculo() tax.Profile {
	p := vendaRegimeNormal()
	p.CFOPInternal, p.CFOPInterstate = "5101", "6101"
	p.ICMS = tax.ICMSRule{Code: "00", Rate: d("12", 2)}
	p.IS = &tax.ISRule{CST: "000", ClassTrib: "000001", Rate: d("6.3", 4)}
	return p
}

func TestImpostoSeletivoAdValoremEntraNaBaseDoIBSCBS(t *testing.T) {
	res, err := tax.Compute(item("1", "100000"), vendaVeiculo(), rates2027, tax.Context{})
	if err != nil {
		t.Fatal(err)
	}
	im := res.Imposto
	// ICMS 12% = 12.000,00; PIS/COFINS extintos.
	// Base do IS: 100.000 − 12.000 = 88.000,00; IS 6,3% = 5.544,00.
	// Base do IBS/CBS: 88.000 + 5.544 = 93.544,00 (o IS integra a base, LC 214, art. 12, § 1º).
	//   CBS 10,4% = 9.728,576 → 9.728,58; IBS UF e Mun 0,05% = 46,772 → 46,77 cada.
	if im.PIS != nil || im.COFINS != nil {
		t.Errorf("PIS/COFINS extintos ainda no item: %+v %+v", im.PIS, im.COFINS)
	}
	if im.IS == nil || im.IS.VBCIS.String() != "88000.00" || im.IS.PIS.String() != "6.3000" || im.IS.VIS.String() != "5544.00" {
		t.Fatalf("IS: %+v", im.IS)
	}
	g := im.IBSCBS.GIBSCBS
	for name, c := range map[string][2]string{
		"vBC":     {g.VBC.String(), "93544.00"},
		"vCBS":    {g.GCBS.VCBS.String(), "9728.58"},
		"vIBSUF":  {g.GIBSUF.VIBSUF.String(), "46.77"},
		"vIBSMun": {g.GIBSMun.VIBSMun.String(), "46.77"},
		"vIBS":    {g.VIBS.String(), "93.54"},
	} {
		if c[0] != c[1] {
			t.Errorf("%s = %s, esperava %s", name, c[0], c[1])
		}
	}
}

func TestImpostoSeletivoComAliquotaEspecifica(t *testing.T) {
	p := vendaVeiculo()
	p.ICMS = tax.ICMSRule{Code: "40"}
	p.IS = &tax.ISRule{CST: "000", ClassTrib: "000001", Rate: d("10", 4), SpecificRate: d("1.2", 4), Unit: "LT"}
	it := item("10", "5")
	it.SelectiveQuantity = d("2.5", 4) // litros de álcool
	res, err := tax.Compute(it, p, rates2027, tax.Context{})
	if err != nil {
		t.Fatal(err)
	}
	// 50,00 × 10% = 5,00 + 2,5 × 1,20 = 3,00 → IS 8,00; base do IBS/CBS 58,00; CBS 6,032 → 6,03
	is := res.Imposto.IS
	if is.VIS.String() != "8.00" || is.QTrib.String() != "2.5000" || is.UTrib != "LT" || is.AdRemIS.String() != "1.2000" {
		t.Errorf("IS específico: %+v", is)
	}
	if v := res.Imposto.IBSCBS.GIBSCBS.GCBS.VCBS.String(); v != "6.03" {
		t.Errorf("CBS sobre a base com IS: %s", v)
	}
}

// O perfil do IS pode ser cadastrado antes: enquanto a fase não liga o IS, ele é ignorado.
func TestImpostoSeletivoForaDeVigencia(t *testing.T) {
	r := rates2027
	r.Phase.SelectiveTax = false
	res, err := tax.Compute(item("1", "100000"), vendaVeiculo(), r, tax.Context{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Imposto.IS != nil || res.Imposto.IBSCBS.GIBSCBS.VBC.String() != "88000.00" {
		t.Errorf("IS antes da vigência: %+v, base %s", res.Imposto.IS, res.Imposto.IBSCBS.GIBSCBS.VBC)
	}
	// Mas a regra errada é recusada já no cadastro, não no dia em que o IS começa.
	p := vendaVeiculo()
	p.IS.SpecificRate = d("1", 4) // sem unidade
	if _, err := tax.Compute(item("1", "10"), p, r, tax.Context{}); !errors.Is(err, tax.ErrInvalidRule) {
		t.Errorf("alíquota específica sem uTrib: %v", err)
	}
}

func TestTransicaoReduzICMS(t *testing.T) {
	p := vendaRegimeNormal()
	p.ICMS.FCPRate = d("2", 2)
	r := rates2026
	r.Phase.ICMSReduction = d("10", 2) // 2029: vale 90% da alíquota
	res, err := tax.Compute(item("1", "100"), p, r, tax.Context{})
	if err != nil {
		t.Fatal(err)
	}
	g := res.Imposto.ICMS.ICMS00
	if g.PICMS.String() != "16.2000" || g.VICMS.String() != "16.20" || g.PFCP.String() != "1.8000" || g.VFCP.String() != "1.80" {
		t.Errorf("ICMS em 2029: pICMS %s vICMS %s pFCP %s vFCP %s", g.PICMS, g.VICMS, g.PFCP, g.VFCP)
	}
	r.Phase.ICMSReduction = d("100", 2) // 2033: extinto
	res, _ = tax.Compute(item("1", "100"), p, r, tax.Context{})
	if v := res.Imposto.ICMS.ICMS00.VICMS.String(); v != "0.00" {
		t.Errorf("ICMS em 2033: %s", v)
	}
}

// CST 515: insumo agropecuário com redução de 60% e diferimento.
func TestDiferimento(t *testing.T) {
	p := vendaRegimeNormal()
	p.ICMS = tax.ICMSRule{Code: "40"}
	p.PIS = tax.PISCOFINSRule{CST: "06"}
	p.COFINS = tax.PISCOFINSRule{CST: "06"}
	p.IBSCBS = &tax.IBSCBSRule{CST: "515", ClassTrib: "515001", RateReduction: d("60", 2), DeferralRate: d("50", 2)}
	res, err := tax.Compute(item("1", "1000"), p, rates2026, tax.Context{})
	if err != nil {
		t.Fatal(err)
	}
	g := res.Imposto.IBSCBS.GIBSCBS
	// CBS efetiva 0,36% → 3,60, metade diferida: vDif 1,80 e vCBS 1,80.
	if g.GCBS.GDif == nil || g.GCBS.GDif.VDif.String() != "1.80" || g.GCBS.VCBS.String() != "1.80" ||
		g.GIBSUF.GDif.VDif.String() != "0.20" || g.GIBSUF.VIBSUF.String() != "0.20" {
		t.Errorf("diferimento: CBS %+v %+v, IBS UF %+v", g.GCBS, g.GCBS.GDif, g.GIBSUF)
	}
	tot, err := nfe.ComputeTotals([]nfe.Det{{NItem: 1, Prod: nfe.Prod{VProd: res.VProd, IndTot: 1}, Imposto: res.Imposto}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if v := tot.IBSCBSTot.GCBS.VDif.String(); v != "1.80" {
		t.Errorf("total diferido da CBS: %s", v)
	}
	p.IBSCBS.DeferralRate = d("101", 2)
	if _, err := tax.Compute(item("1", "1000"), p, rates2026, tax.Context{}); !errors.Is(err, tax.ErrInvalidRule) {
		t.Errorf("diferimento acima de 100%%: %v", err)
	}
}

func TestCSOSNPorCRT(t *testing.T) {
	for crt, want := range map[int]bool{1: true, 2: false, 3: false, 4: true} {
		if got := tax.UsesCSOSN(crt); got != want {
			t.Errorf("CRT %d: UsesCSOSN = %v", crt, got)
		}
	}
}

// A nota de 2027 com IS, sem PIS/COFINS e com diferimento passa no XSD oficial.
func TestNota2027PassaNoXSD(t *testing.T) {
	agro := vendaRegimeNormal()
	agro.ICMS = tax.ICMSRule{Code: "40"}
	agro.IBSCBS = &tax.IBSCBSRule{CST: "515", ClassTrib: "515001", RateReduction: d("60", 2), DeferralRate: d("50", 2)}
	var items []nfe.Det
	for i, c := range []struct {
		it tax.Item
		p  tax.Profile
	}{{item("1", "100000"), vendaVeiculo()}, {item("2", "450"), agro}} {
		res, err := tax.Compute(c.it, c.p, rates2027, tax.Context{})
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, nfe.Det{NItem: i + 1, Prod: nfe.Prod{
			CProd: "P" + string(rune('1'+i)), CEAN: "SEM GTIN", XProd: "ITEM", NCM: "87032310", CFOP: res.CFOP,
			UCom: "UN", QCom: c.it.Quantity, VUnCom: c.it.UnitPrice, VProd: res.VProd,
			CEANTrib: "SEM GTIN", UTrib: "UN", QTrib: c.it.Quantity, VUnTrib: c.it.UnitPrice, IndTot: 1,
		}, Imposto: res.Imposto})
	}
	total, err := nfe.ComputeTotals(items, true)
	if err != nil {
		t.Fatal(err)
	}
	if total.ISTot == nil || total.ISTot.VIS.String() != "5544.00" {
		t.Errorf("total do IS: %+v", total.ISTot)
	}
	ide, id := nfetest.Ide(t, 55, 100)
	n := &nfe.NFe{InfNFe: nfe.InfNFe{ID: id, Ide: ide, Emit: nfetest.Emit(3),
		Dest: &nfe.Dest{CNPJ: "99888777000166", XNome: "NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL", IndIEDest: 9},
		Det:  items, Total: total, Transp: nfe.Transp{ModFrete: 9},
		Pag: nfe.Pag{DetPag: []nfe.DetPag{{TPag: "17", VPag: total.ICMSTot.VNF}}}}}
	nfetest.MustValidateXSD(t, nfetest.Sign(t, n))
}
