// Package tax calcula os tributos de um item da NF-e: os atuais (ICMS, IPI, PIS, COFINS)
// e os da reforma (IBS, CBS e Imposto Seletivo), lado a lado, como a transição de 2026 a
// 2033 exige. O que a transição muda em cada ano (redução do ICMS, extinção de PIS/COFINS,
// início do IS) vem na Phase das Rates, também lida da tabela por vigência.
//
// Não decide enquadramento: quem diz o CST, o CSOSN e as alíquotas de ICMS, PIS e COFINS é
// o Profile, definido pelo contador da empresa. O que este pacote garante é a conta:
// base, alíquota, redução e arredondamento, sempre em ponto fixo e arredondando UMA vez por
// valor (Constituição, Art. 5).
//
// As alíquotas de IBS e CBS não estão aqui nem no Profile: vêm de Rates, que o chamador lê
// da tabela por vigência. Elas ainda vão mudar (Constituição, Art. 12).
package tax

import (
	"errors"
	"fmt"
	"strings"

	"github.com/alfredokang/app-notalivre-backend/pkg/decimal"
	"github.com/alfredokang/app-notalivre-backend/pkg/nfe"
)

// Dec é o número de ponto fixo.
type Dec = decimal.Fixed

var (
	ErrUnsupportedCST = errors.New("tax: CST/CSOSN não suportado por este cálculo")
	ErrInvalidItem    = errors.New("tax: item inválido")
	ErrRegime         = errors.New("tax: CST com CRT 1 ou 4, ou CSOSN com CRT 2 ou 3 (o CRT 2 usa CST)")
	ErrInvalidRule    = errors.New("tax: regra do perfil inválida")
)

// ICMSRule é o ICMS do perfil.
type ICMSRule struct {
	// CST (regime normal: 00, 20, 40, 41, 50, 60, 90) ou CSOSN (Simples: 101, 102, 103,
	// 300, 400, 500, 900).
	Code string
	// Rate é o pICMS (00, 20, 90, 900).
	Rate Dec
	// BaseReduction é o pRedBC, em percentual (20).
	BaseReduction Dec
	// FCPRate é o pFCP (fundo de combate à pobreza), quando a UF cobra.
	FCPRate Dec
	// SimplesCreditRate é o pCredSN (101), a alíquota de crédito que o Simples permite.
	SimplesCreditRate Dec
	// SpecificRate é a alíquota ad rem do ICMS monofásico dos combustíveis, em reais por
	// unidade: o adRemICMS (CST 02, quem produz ou importa) ou o adRemICMSRet (CST 61, o
	// ICMS cobrado anteriormente, informado por distribuidora e posto).
	SpecificRate Dec
}

// PISCOFINSRule é o PIS ou a COFINS do perfil.
type PISCOFINSRule struct {
	CST  string // 01, 02 por alíquota; 04 a 09 não tributado; 49 a 99 outras
	Rate Dec    // pPIS ou pCOFINS
}

// IPIRule é o IPI do perfil. nil no Profile = não informa IPI (comércio, em geral).
type IPIRule struct {
	CST       string // 00, 49, 50, 99 tributado; 01 a 05, 51 a 55 não tributado
	Rate      Dec
	LegalCode string // cEnq, o código de enquadramento legal; "999" quando não há
}

// IBSCBSRule é o IBS/CBS do perfil. nil = não informa (permitido ao Simples em 2026).
type IBSCBSRule struct {
	CST       string // 000 tributação integral, 200 alíquota reduzida, 410 imunidade...
	ClassTrib string // cClassTrib da tabela oficial
	// RateReduction é o pRedAliq: o percentual de redução da alíquota dos regimes
	// diferenciados da LC 214/2025 (60% para alimentos da cesta estendida, por exemplo).
	RateReduction Dec
	// DeferralRate é o pDif: o percentual do IBS e da CBS diferido para a etapa seguinte
	// (CST 510, energia elétrica; CST 515, insumos agropecuários do Anexo IX, que somam
	// diferimento e redução). O valor diferido sai do vIBSUF, do vIBSMun e do vCBS e vai
	// para o gDif de cada um.
	DeferralRate Dec
	// NoTax: CST de imunidade, isenção ou suspensão — o grupo vai sem gIBSCBS.
	NoTax bool
	// Monophasic: combustível no regime monofásico (CST 620). O grupo sai como
	// gIBSCBSMono, com alíquota ad rem, em vez do gIBSCBS.
	Monophasic *MonophasicRule
	// PresumedCredit: crédito presumido da operação (gCredPresOper), calculado sobre a
	// base do IBS/CBS. Convive com a tributação do item, e também com NoTax.
	PresumedCredit *PresumedCreditRule
}

// MonophasicRule é o IBS e a CBS monofásicos de um combustível, em reais por unidade
// (LC 214/2025, arts. 172 e seguintes). As alíquotas ad rem são uniformes no país e
// fixadas por ato próprio; ficam no perfil do produto, como as do IS.
type MonophasicRule struct {
	// IBSRate e CBSRate são o adRemIBS e o adRemCBS. Na tributação padrão (cClassTrib
	// 620001, quem produz ou importa) geram o gMonoPadrao.
	IBSRate Dec
	CBSRate Dec
	// RetentionIBSRate e RetentionCBSRate geram o gMonoReten, de quem retém pelo
	// adquirente (620002, 620003). Zero = sem retenção.
	RetentionIBSRate Dec
	RetentionCBSRate Dec
	// ChargedBefore: o tributo já foi cobrado na etapa anterior (620006, quem revende).
	// Sai só o gMonoRet, informativo, calculado com IBSRate e CBSRate, e nada é devido.
	ChargedBefore bool
}

// PresumedCreditRule é a hipótese de crédito presumido da operação: compra de produtor
// rural ou de transportador autônomo não contribuintes, de resíduos para reciclagem, de bens
// usados de pessoa física, regime automotivo, ZFM e áreas de livre comércio.
type PresumedCreditRule struct {
	// Code é o cCredPres, 2 dígitos, da tabela oficial.
	Code string
	// IBSRate e CBSRate são o pCredPres de cada tributo, fixados em ato do Executivo e do
	// Comitê Gestor. Zero = a hipótese não dá crédito desse tributo (o grupo não sai).
	IBSRate Dec
	CBSRate Dec
	// Suspensive: o crédito depende de condição suspensiva e vai em vCredPresCondSus.
	Suspensive bool
}

// ISRule é o Imposto Seletivo do perfil. nil = o produto não está no campo do IS.
//
// A alíquota é do produto, como a do IPI que ele substitui: o fabricante a apura pela
// TIPI, pelo fator de conversão e, nos veículos, pelos critérios de sustentabilidade
// (MP 1.399/2026, art. 3º e anexos). Por isso fica no perfil, definido pelo contador, e não
// na tabela geral de alíquotas. Se o IS está em vigor na data, quem diz é a fase da
// transição (Phase.SelectiveTax): o mesmo perfil serve antes e depois do início.
type ISRule struct {
	CST       string // CSTIS, 3 dígitos
	ClassTrib string // cClassTribIS, 6 dígitos
	// Rate é o pIS, a alíquota ad valorem, em percentual.
	Rate Dec
	// SpecificRate é o adRemIS: o valor em reais por unidade de Unit (cigarros por
	// vintena, bebidas por litro de álcool). Zero quando não há alíquota específica.
	SpecificRate Dec
	// Unit é o uTrib do IS, obrigatório com SpecificRate.
	Unit string
	// NoTax: CST de IS sem incidência — o grupo vai só com CSTIS e cClassTribIS.
	NoTax bool
}

// Profile é a regra fiscal de uma operação, como o contador define.
type Profile struct {
	CFOPInternal   string // venda dentro da UF (5102)
	CFOPInterstate string // venda para outra UF (6102)
	ICMS           ICMSRule
	PIS            PISCOFINSRule
	COFINS         PISCOFINSRule
	IPI            *IPIRule
	IBSCBS         *IBSCBSRule
	IS             *ISRule
	// ExcludeICMSFromPISBase tira o ICMS destacado da base do PIS e da COFINS (STF, Tema
	// 69). É decisão do contador, não deste pacote; por isso não há valor padrão escondido.
	ExcludeICMSFromPISBase bool
}

// Rates são as alíquotas de IBS e CBS vigentes na data da emissão, para a UF e o município
// do fato gerador.
type Rates struct {
	CBS    Dec
	IBSUF  Dec
	IBSMun Dec
	// Phase é a fase da transição na data (EC 132/2023, ADCT, arts. 125 a 128).
	Phase Phase
	// Version identifica a linha da tabela de onde vieram, para o snapshot da nota.
	Version string
}

// Phase é o que a transição de 2026 a 2033 muda no cálculo. O valor zero é 2026: tudo
// convive, nada é reduzido e o IS ainda não existe. Vem da tabela de fases por vigência,
// nunca de um "if ano >= 2029" (Constituição, Art. 12).
type Phase struct {
	// ICMSReduction é quanto das alíquotas de ICMS deixa de valer, em percentual: 10 em
	// 2029, 20 em 2030, 30 em 2031, 40 em 2032 e 100 em 2033 (ADCT, art. 128). Vale para o
	// pICMS e o pFCP do perfil.
	ICMSReduction Dec
	// PISCOFINSExtinct: PIS e COFINS foram extintos (a partir de 2027, EC 132/2023,
	// ADCT, art. 126). Os grupos PIS e COFINS saem do item, e o perfil não precisa mudar.
	PISCOFINSExtinct bool
	// SelectiveTax: o Imposto Seletivo está em vigor (MP 1.399/2026, art. 19: efeitos a
	// partir de 02/02/2027). Antes disso, a ISRule do perfil é ignorada.
	SelectiveTax bool
}

// Item é a operação de um item.
type Item struct {
	Origin    int // orig do ICMS: 0 nacional, 1 estrangeira importação direta...
	Quantity  Dec // qCom
	UnitPrice Dec // vUnCom
	Discount  Dec // vDesc do item
	Freight   Dec // vFrete rateado no item
	Insurance Dec
	Other     Dec
	// SelectiveQuantity é o qTrib do IS, na unidade da ISRule (litros de álcool, vintenas).
	// Zero = a própria quantidade do item.
	SelectiveQuantity Dec
	// MonophasicQuantity é a quantidade tributada no monofásico (qBCMono), na unidade da
	// alíquota ad rem (litros, em geral). Zero = a própria quantidade do item.
	MonophasicQuantity Dec
}

// Context é o que da operação muda o cálculo.
type Context struct {
	// Simples: o ICMS sai por CSOSN, o que vale para o CRT 1 (Simples Nacional) e o 4 (MEI).
	// O CRT 2 (Simples com receita acima do sublimite) apura o ICMS fora do DAS e usa CST,
	// como o regime normal: CSOSN com CRT 2 é a rejeição 591.
	Simples    bool
	Interstate bool // idDest = 2
}

// UsesCSOSN diz se o CRT do emitente informa o ICMS por CSOSN (1 e 4) ou por CST (2 e 3).
func UsesCSOSN(crt int) bool { return crt == 1 || crt == 4 }

// Result é o item calculado.
type Result struct {
	CFOP    string
	VProd   Dec
	Imposto nfe.Imposto
}

// Compute calcula os tributos do item.
//
// Bases:
//   - vProd = qCom × vUnCom, arredondado a 2 casas uma única vez.
//   - ICMS: vProd + frete + seguro + outras − desconto (com pRedBC no CST 20).
//   - PIS/COFINS: a mesma base, menos o ICMS se o perfil mandar excluir.
//   - IBS/CBS: a mesma base menos ICMS, FCP, PIS e COFINS — na transição esses tributos não
//     integram a base (LC 214/2025, art. 12, e a regra de validação da NT 2025.002).
func Compute(it Item, p Profile, r Rates, ctx Context) (Result, error) {
	if it.Quantity.IsNegative() || it.Quantity.IsZero() || it.UnitPrice.IsNegative() || it.Discount.IsNegative() {
		return Result{}, ErrInvalidItem
	}
	vProd, err := it.Quantity.Mul(it.UnitPrice, 2, decimal.HalfUp)
	if err != nil {
		return Result{}, err
	}
	base := vProd
	for _, v := range []Dec{it.Freight, it.Insurance, it.Other} {
		if base, err = base.Add(v); err != nil {
			return Result{}, err
		}
	}
	if base, err = base.Sub(it.Discount); err != nil {
		return Result{}, err
	}
	base = money(base)
	if base.IsNegative() {
		return Result{}, fmt.Errorf("%w: desconto maior que o valor do item", ErrInvalidItem)
	}

	res := Result{CFOP: p.CFOPInternal, VProd: vProd}
	if ctx.Interstate {
		res.CFOP = p.CFOPInterstate
	}

	monoQty := it.MonophasicQuantity
	if monoQty.IsZero() {
		monoQty = it.Quantity
	}
	icms, vICMS, vFCP, err := computeICMS(it.Origin, phasedICMS(p.ICMS, r.Phase), base, monoQty, ctx.Simples)
	if err != nil {
		return Result{}, err
	}
	res.Imposto.ICMS = icms

	// PIS e COFINS: extintos a partir de 2027. O CST do perfil continua sendo conferido,
	// para o perfil cadastrado em 2026 não falhar só quando a fase mudar.
	var vPIS, vCOFINS Dec
	pisBase := base
	if p.ExcludeICMSFromPISBase {
		if pisBase, err = base.Sub(vICMS); err != nil {
			return Result{}, err
		}
	}
	pis, vp, err := computePIS(p.PIS, pisBase)
	if err != nil {
		return Result{}, err
	}
	cofins, vc, err := computeCOFINS(p.COFINS, pisBase)
	if err != nil {
		return Result{}, err
	}
	if !r.Phase.PISCOFINSExtinct {
		res.Imposto.PIS, res.Imposto.COFINS, vPIS, vCOFINS = pis, cofins, vp, vc
	}

	if p.IPI != nil {
		if res.Imposto.IPI, err = computeIPI(*p.IPI, base); err != nil {
			return Result{}, err
		}
	}

	// A base do IS e do IBS/CBS é a mesma até aqui: a operação sem ICMS, FCP, PIS e COFINS
	// (LC 214/2025, art. 12, § 2º; MP 1.399/2026, art. 3º, § 4º, para o IS). O IS, depois
	// de calculado, entra na base do IBS/CBS (art. 12, § 1º).
	netBase := base
	for _, v := range []Dec{vICMS, vFCP, vPIS, vCOFINS} {
		if netBase, err = netBase.Sub(v); err != nil {
			return Result{}, err
		}
	}
	netBase = money(netBase)

	ibsBase := netBase
	if p.IS != nil {
		if err := validateIS(*p.IS); err != nil {
			return Result{}, err
		}
		if r.Phase.SelectiveTax {
			qty := it.SelectiveQuantity
			if qty.IsZero() {
				qty = it.Quantity
			}
			is, vIS, err := computeIS(*p.IS, netBase, qty)
			if err != nil {
				return Result{}, err
			}
			res.Imposto.IS = is
			if ibsBase, err = ibsBase.Add(vIS); err != nil {
				return Result{}, err
			}
		}
	}

	if p.IBSCBS != nil {
		if res.Imposto.IBSCBS, err = computeIBSCBS(*p.IBSCBS, r, money(ibsBase), monoQty); err != nil {
			return Result{}, err
		}
	}
	return res, nil
}

// phasedICMS aplica a redução da transição às alíquotas de ICMS e FCP do perfil: em 2029
// vale 90% da alíquota, em 2030 80%, e assim até a extinção em 2033 (ADCT, art. 128). O
// perfil continua com a alíquota cheia da legislação estadual; quem reduz é a fase.
func phasedICMS(r ICMSRule, ph Phase) ICMSRule {
	if ph.ICMSReduction.IsZero() {
		return r
	}
	keep := subFrom100(ph.ICMSReduction)
	if keep.IsNegative() {
		keep = Dec{}
	}
	for _, f := range []*Dec{&r.Rate, &r.FCPRate, &r.SpecificRate} {
		if f.IsZero() {
			continue
		}
		if v, err := f.Percent(keep, 4, decimal.HalfUp); err == nil {
			*f = v
		}
	}
	return r
}

// validateIS confere a regra do IS no cadastro, mesmo antes de o IS entrar em vigor.
func validateIS(r ISRule) error {
	if len(r.CST) != 3 || strings.Trim(r.CST, "0123456789") != "" {
		return fmt.Errorf("%w: CSTIS %q", ErrUnsupportedCST, r.CST)
	}
	if len(r.ClassTrib) != 6 || strings.Trim(r.ClassTrib, "0123456789") != "" {
		return fmt.Errorf("%w: cClassTribIS %q", ErrInvalidRule, r.ClassTrib)
	}
	if r.NoTax {
		return nil
	}
	hundred := decimal.MustNew(100, 0)
	if r.Rate.IsNegative() || r.Rate.Cmp(hundred) > 0 || r.SpecificRate.IsNegative() {
		return fmt.Errorf("%w: alíquota do IS", ErrInvalidRule)
	}
	if !r.SpecificRate.IsZero() && (r.Unit == "" || len(r.Unit) > 6) {
		return fmt.Errorf("%w: a alíquota específica do IS exige a unidade (uTrib, até 6 caracteres)", ErrInvalidRule)
	}
	return nil
}

// computeIS calcula o Imposto Seletivo: a parcela ad valorem (base × pIS) mais a
// específica (qTrib × adRemIS), somadas antes do arredondamento único a 2 casas.
func computeIS(r ISRule, base, qty Dec) (*nfe.IS, Dec, error) {
	g := &nfe.IS{CSTIS: r.CST, CClassTribIS: r.ClassTrib}
	if r.NoTax {
		return g, Dec{}, nil
	}
	v, err := base.Percent(r.Rate, 8, decimal.HalfUp)
	if err != nil {
		return nil, Dec{}, err
	}
	g.VBCIS, g.PIS = base.Ptr(), rate4(r.Rate).Ptr()
	if !r.SpecificRate.IsZero() {
		q, err := qty.Rescale(4, decimal.HalfUp)
		if err != nil {
			return nil, Dec{}, err
		}
		spec, err := q.Mul(rate4(r.SpecificRate), 8, decimal.HalfUp)
		if err != nil {
			return nil, Dec{}, err
		}
		if v, err = v.Add(spec); err != nil {
			return nil, Dec{}, err
		}
		g.AdRemIS, g.UTrib, g.QTrib = rate4(r.SpecificRate).Ptr(), r.Unit, q.Ptr()
	}
	vIS := money(v)
	g.VIS = vIS.Ptr()
	return g, vIS, nil
}

func money(v Dec) Dec {
	out, _ := v.Rescale(2, decimal.HalfUp)
	return out
}

func rate4(v Dec) Dec {
	out, _ := v.Rescale(4, decimal.HalfUp)
	return out
}

func pct(base, rate Dec) (Dec, error) { return base.Percent(rate, 2, decimal.HalfUp) }

func computeICMS(orig int, r ICMSRule, base, monoQty Dec, simples bool) (icms *nfe.ICMS, vICMS, vFCP Dec, err error) {
	isCSOSN := len(r.Code) == 3
	if isCSOSN != simples {
		return nil, Dec{}, Dec{}, ErrRegime
	}
	switch r.Code {
	case "00":
		v, err := pct(base, r.Rate)
		if err != nil {
			return nil, Dec{}, Dec{}, err
		}
		g := &nfe.ICMS00{Orig: orig, CST: "00", ModBC: 3, VBC: base, PICMS: rate4(r.Rate), VICMS: v}
		if !r.FCPRate.IsZero() {
			f, err := pct(base, r.FCPRate)
			if err != nil {
				return nil, Dec{}, Dec{}, err
			}
			g.PFCP, g.VFCP, vFCP = rate4(r.FCPRate).Ptr(), f.Ptr(), f
		}
		return &nfe.ICMS{ICMS00: g}, v, vFCP, nil
	case "20":
		reduced, err := base.Percent(subFrom100(r.BaseReduction), 2, decimal.HalfUp)
		if err != nil {
			return nil, Dec{}, Dec{}, err
		}
		v, err := pct(reduced, r.Rate)
		if err != nil {
			return nil, Dec{}, Dec{}, err
		}
		return &nfe.ICMS{ICMS20: &nfe.ICMS20{Orig: orig, CST: "20", ModBC: 3, PRedBC: rate4(r.BaseReduction),
			VBC: reduced, PICMS: rate4(r.Rate), VICMS: v}}, v, Dec{}, nil
	case "02", "61":
		// Monofásico ad rem. No CST 02 o ICMS é da própria operação e sai da base do IBS/CBS
		// como qualquer ICMS na transição; no 61 ele foi cobrado antes e não é desta operação.
		if r.SpecificRate.IsNegative() || r.SpecificRate.IsZero() {
			return nil, Dec{}, Dec{}, fmt.Errorf("%w: o ICMS monofásico exige a alíquota ad rem", ErrInvalidRule)
		}
		// No grupo do ICMS a quantidade tem 2 casas (no do IBS/CBS, 4); o valor sai dela.
		q, err := monoQty.Rescale(2, decimal.HalfUp)
		if err != nil {
			return nil, Dec{}, Dec{}, err
		}
		v, err := q.Mul(rate4(r.SpecificRate), 2, decimal.HalfUp)
		if err != nil {
			return nil, Dec{}, Dec{}, err
		}
		if r.Code == "02" {
			return &nfe.ICMS{ICMS02: &nfe.ICMS02{Orig: orig, CST: "02", QBCMono: q.Ptr(),
				AdRemICMS: rate4(r.SpecificRate), VICMSMono: v}}, v, Dec{}, nil
		}
		return &nfe.ICMS{ICMS61: &nfe.ICMS61{Orig: orig, CST: "61", QBCMonoRet: q.Ptr(),
			AdRemICMSRet: rate4(r.SpecificRate), VICMSMonoRet: v}}, Dec{}, Dec{}, nil
	case "40", "41", "50":
		return &nfe.ICMS{ICMS40: &nfe.ICMS40{Orig: orig, CST: r.Code}}, Dec{}, Dec{}, nil
	case "60":
		return &nfe.ICMS{ICMS60: &nfe.ICMS60{Orig: orig, CST: "60"}}, Dec{}, Dec{}, nil
	case "90":
		if r.Rate.IsZero() {
			return &nfe.ICMS{ICMS90: &nfe.ICMS90{Orig: orig, CST: "90"}}, Dec{}, Dec{}, nil
		}
		v, err := pct(base, r.Rate)
		if err != nil {
			return nil, Dec{}, Dec{}, err
		}
		mod := 3
		return &nfe.ICMS{ICMS90: &nfe.ICMS90{Orig: orig, CST: "90", ModBC: &mod, VBC: base.Ptr(),
			PICMS: rate4(r.Rate).Ptr(), VICMS: v.Ptr()}}, v, Dec{}, nil
	case "101":
		credit, err := pct(base, r.SimplesCreditRate)
		if err != nil {
			return nil, Dec{}, Dec{}, err
		}
		return &nfe.ICMS{ICMSSN101: &nfe.ICMSSN101{Orig: orig, CSOSN: "101",
			PCredSN: rate4(r.SimplesCreditRate), VCredICMSSN: credit}}, Dec{}, Dec{}, nil
	case "102", "103", "300", "400":
		return &nfe.ICMS{ICMSSN102: &nfe.ICMSSN102{Orig: orig, CSOSN: r.Code}}, Dec{}, Dec{}, nil
	case "500":
		return &nfe.ICMS{ICMSSN500: &nfe.ICMSSN500{Orig: orig, CSOSN: "500"}}, Dec{}, Dec{}, nil
	case "900":
		if r.Rate.IsZero() {
			return &nfe.ICMS{ICMSSN900: &nfe.ICMSSN900{Orig: orig, CSOSN: "900"}}, Dec{}, Dec{}, nil
		}
		v, err := pct(base, r.Rate)
		if err != nil {
			return nil, Dec{}, Dec{}, err
		}
		mod := 3
		return &nfe.ICMS{ICMSSN900: &nfe.ICMSSN900{Orig: orig, CSOSN: "900", ModBC: &mod, VBC: base.Ptr(),
			PICMS: rate4(r.Rate).Ptr(), VICMS: v.Ptr()}}, v, Dec{}, nil
	}
	return nil, Dec{}, Dec{}, fmt.Errorf("%w: ICMS %q", ErrUnsupportedCST, r.Code)
}

// subFrom100 devolve 100 − p, para aplicar uma redução percentual.
func subFrom100(p Dec) Dec {
	out, _ := decimal.MustNew(100, 0).Sub(p)
	return out
}

func computePIS(r PISCOFINSRule, base Dec) (*nfe.PIS, Dec, error) {
	switch {
	case r.CST == "01" || r.CST == "02":
		v, err := pct(base, r.Rate)
		return &nfe.PIS{PISAliq: &nfe.PISAliq{CST: r.CST, VBC: base, PPIS: rate4(r.Rate), VPIS: v}}, v, err
	case r.CST >= "04" && r.CST <= "09":
		return &nfe.PIS{PISNT: &nfe.PISNT{CST: r.CST}}, Dec{}, nil
	case r.CST >= "49" && r.CST <= "99":
		b, v := money(Dec{}), money(Dec{})
		var err error
		if !r.Rate.IsZero() {
			b = base
			v, err = pct(base, r.Rate)
		}
		return &nfe.PIS{PISOutr: &nfe.PISOutr{CST: r.CST, VBC: b, PPIS: rate4(r.Rate), VPIS: v}}, v, err
	}
	return nil, Dec{}, fmt.Errorf("%w: PIS %q", ErrUnsupportedCST, r.CST)
}

func computeCOFINS(r PISCOFINSRule, base Dec) (*nfe.COFINS, Dec, error) {
	pis, v, err := computePIS(r, base)
	if err != nil {
		return nil, Dec{}, fmt.Errorf("%w (COFINS)", err)
	}
	switch {
	case pis.PISAliq != nil:
		g := pis.PISAliq
		return &nfe.COFINS{COFINSAliq: &nfe.COFINSAliq{CST: g.CST, VBC: g.VBC, PCOFINS: g.PPIS, VCOFINS: g.VPIS}}, v, nil
	case pis.PISNT != nil:
		return &nfe.COFINS{COFINSNT: &nfe.COFINSNT{CST: pis.PISNT.CST}}, v, nil
	default:
		g := pis.PISOutr
		return &nfe.COFINS{COFINSOutr: &nfe.COFINSOutr{CST: g.CST, VBC: g.VBC, PCOFINS: g.PPIS, VCOFINS: g.VPIS}}, v, nil
	}
}

func computeIPI(r IPIRule, base Dec) (*nfe.IPI, error) {
	enq := r.LegalCode
	if enq == "" {
		enq = "999"
	}
	switch r.CST {
	case "00", "49", "50", "99":
		v, err := pct(base, r.Rate)
		return &nfe.IPI{CEnq: enq, IPITrib: &nfe.IPITrib{CST: r.CST, VBC: base, PIPI: rate4(r.Rate), VIPI: v}}, err
	case "01", "02", "03", "04", "05", "51", "52", "53", "54", "55":
		return &nfe.IPI{CEnq: enq, IPINT: &nfe.IPINT{CST: r.CST}}, nil
	}
	return nil, fmt.Errorf("%w: IPI %q", ErrUnsupportedCST, r.CST)
}

// computeIBSCBS aplica as alíquotas vigentes, com a redução do regime diferenciado quando o
// perfil tem. A alíquota efetiva é p × (1 − pRedAliq/100), arredondada a 4 casas como o
// leiaute exige, e o valor sai dela.
//
// Com diferimento (pDif), o valor diferido é pDif% do tributo calculado, arredondado a 2
// casas, e o valor devido é o calculado menos o diferido — a conta do gDif no leiaute.
func computeIBSCBS(r IBSCBSRule, rates Rates, base, monoQty Dec) (*nfe.IBSCBS, error) {
	g := &nfe.IBSCBS{CST: r.CST, CClassTrib: r.ClassTrib}
	if r.PresumedCredit != nil {
		cred, err := computePresumedCredit(*r.PresumedCredit, base)
		if err != nil {
			return nil, err
		}
		g.GCredPresOper = cred
	}
	if r.Monophasic != nil {
		if r.CST != "620" {
			return nil, fmt.Errorf("%w: a regra monofásica exige o CST 620, não %q", ErrInvalidRule, r.CST)
		}
		mono, err := computeMonophasic(*r.Monophasic, monoQty)
		if err != nil {
			return nil, err
		}
		g.GIBSCBSMono = mono
		return g, nil
	}
	if r.NoTax {
		return g, nil
	}
	hundred := decimal.MustNew(100, 0)
	if r.RateReduction.IsNegative() || r.RateReduction.Cmp(hundred) > 0 ||
		r.DeferralRate.IsNegative() || r.DeferralRate.Cmp(hundred) > 0 {
		return nil, fmt.Errorf("%w: redução e diferimento do IBS/CBS vão de 0 a 100", ErrInvalidRule)
	}
	type share struct {
		p   Dec
		red *nfe.GRed
		dif *nfe.GDif
		v   Dec
	}
	part := func(rate Dec) (share, error) {
		effective := rate4(rate)
		var red *nfe.GRed
		if !r.RateReduction.IsZero() {
			e, err := rate.Percent(subFrom100(r.RateReduction), 4, decimal.HalfUp)
			if err != nil {
				return share{}, err
			}
			effective = e
			red = &nfe.GRed{PRedAliq: rate4(r.RateReduction), PAliqEfet: e}
		}
		v, err := pct(base, effective)
		if err != nil {
			return share{}, err
		}
		var dif *nfe.GDif
		if !r.DeferralRate.IsZero() {
			vDif, err := pct(v, r.DeferralRate)
			if err != nil {
				return share{}, err
			}
			if v, err = v.Sub(vDif); err != nil {
				return share{}, err
			}
			dif = &nfe.GDif{PDif: rate4(r.DeferralRate), VDif: vDif}
		}
		return share{p: rate4(rate), red: red, dif: dif, v: money(v)}, nil
	}
	uf, err := part(rates.IBSUF)
	if err != nil {
		return nil, err
	}
	mun, err := part(rates.IBSMun)
	if err != nil {
		return nil, err
	}
	cbs, err := part(rates.CBS)
	if err != nil {
		return nil, err
	}
	vIBS, err := uf.v.Add(mun.v)
	if err != nil {
		return nil, err
	}
	g.GIBSCBS = &nfe.GIBSCBS{
		VBC:     base,
		GIBSUF:  nfe.GIBSUF{PIBSUF: uf.p, GDif: uf.dif, GRed: uf.red, VIBSUF: uf.v},
		GIBSMun: nfe.GIBSMun{PIBSMun: mun.p, GDif: mun.dif, GRed: mun.red, VIBSMun: mun.v},
		VIBS:    money(vIBS),
		GCBS:    nfe.GCBS{PCBS: cbs.p, GDif: cbs.dif, GRed: cbs.red, VCBS: cbs.v},
	}
	return g, nil
}

// computeMonophasic calcula o IBS e a CBS monofásicos: quantidade × alíquota ad rem,
// arredondado a 2 casas uma vez por valor. O total do item é o padrão mais a retenção; o
// retido anteriormente é só informativo.
func computeMonophasic(r MonophasicRule, qty Dec) (*nfe.GIBSCBSMono, error) {
	for _, v := range []Dec{r.IBSRate, r.CBSRate, r.RetentionIBSRate, r.RetentionCBSRate} {
		if v.IsNegative() {
			return nil, fmt.Errorf("%w: alíquota ad rem negativa", ErrInvalidRule)
		}
	}
	q, err := qty.Rescale(4, decimal.HalfUp)
	if err != nil {
		return nil, err
	}
	times := func(rate Dec) (Dec, error) { return q.Mul(rate4(rate), 2, decimal.HalfUp) }
	ibs, cbs := &nfe.GMonoAdRemIBS{}, &nfe.GMonoAdRemCBS{}
	var totIBS, totCBS Dec
	if r.ChargedBefore {
		vIBS, err := times(r.IBSRate)
		if err != nil {
			return nil, err
		}
		vCBS, err := times(r.CBSRate)
		if err != nil {
			return nil, err
		}
		ibs.GMonoRet, cbs.GMonoRet = &nfe.GMonoRetIBS{VIBSMonoRet: vIBS}, &nfe.GMonoRetCBS{VCBSMonoRet: vCBS}
	} else {
		vIBS, err := times(r.IBSRate)
		if err != nil {
			return nil, err
		}
		vCBS, err := times(r.CBSRate)
		if err != nil {
			return nil, err
		}
		ibs.GMonoPadrao = &nfe.GMonoPadraoIBS{QBCMono: q, AdRemIBS: rate4(r.IBSRate), VIBSMono: vIBS}
		cbs.GMonoPadrao = &nfe.GMonoPadraoCBS{QBCMono: q, AdRemCBS: rate4(r.CBSRate), VCBSMono: vCBS}
		totIBS, totCBS = vIBS, vCBS
		if !r.RetentionIBSRate.IsZero() || !r.RetentionCBSRate.IsZero() {
			rIBS, err := times(r.RetentionIBSRate)
			if err != nil {
				return nil, err
			}
			rCBS, err := times(r.RetentionCBSRate)
			if err != nil {
				return nil, err
			}
			ibs.GMonoReten = &nfe.GMonoRetenIBS{QBCMonoReten: q, AdRemIBSReten: rate4(r.RetentionIBSRate), VIBSMonoReten: rIBS}
			cbs.GMonoReten = &nfe.GMonoRetenCBS{QBCMonoReten: q, AdRemCBSReten: rate4(r.RetentionCBSRate), VCBSMonoReten: rCBS}
			if totIBS, err = totIBS.Add(rIBS); err != nil {
				return nil, err
			}
			if totCBS, err = totCBS.Add(rCBS); err != nil {
				return nil, err
			}
		}
	}
	return &nfe.GIBSCBSMono{GIBSMonoAdRem: ibs, GCBSMonoAdRem: cbs,
		VTotIBSMonoItem: money(totIBS), VTotCBSMonoItem: money(totCBS)}, nil
}

// computePresumedCredit calcula o crédito presumido sobre a base do IBS/CBS do item.
func computePresumedCredit(r PresumedCreditRule, base Dec) (*nfe.GCredPresOper, error) {
	if len(r.Code) != 2 || strings.Trim(r.Code, "0123456789") != "" {
		return nil, fmt.Errorf("%w: cCredPres %q (2 dígitos)", ErrInvalidRule, r.Code)
	}
	hundred := decimal.MustNew(100, 0)
	if r.IBSRate.IsNegative() || r.IBSRate.Cmp(hundred) > 0 || r.CBSRate.IsNegative() || r.CBSRate.Cmp(hundred) > 0 {
		return nil, fmt.Errorf("%w: crédito presumido vai de 0 a 100%%", ErrInvalidRule)
	}
	if r.IBSRate.IsZero() && r.CBSRate.IsZero() {
		return nil, fmt.Errorf("%w: crédito presumido sem percentual de IBS nem de CBS", ErrInvalidRule)
	}
	part := func(rate Dec) (*nfe.GCredPres, error) {
		if rate.IsZero() {
			return nil, nil
		}
		v, err := pct(base, rate)
		if err != nil {
			return nil, err
		}
		g := &nfe.GCredPres{PCredPres: rate4(rate)}
		if r.Suspensive {
			g.VCredPresCondSus = v.Ptr()
		} else {
			g.VCredPres = v.Ptr()
		}
		return g, nil
	}
	ibs, err := part(r.IBSRate)
	if err != nil {
		return nil, err
	}
	cbs, err := part(r.CBSRate)
	if err != nil {
		return nil, err
	}
	return &nfe.GCredPresOper{VBCCredPres: base, CCredPres: r.Code, GIBSCredPres: ibs, GCBSCredPres: cbs}, nil
}
