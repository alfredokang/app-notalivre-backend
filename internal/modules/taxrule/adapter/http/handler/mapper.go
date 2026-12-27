package handler

import (
	"github.com/alfredokang/app-notalivre-backend/internal/modules/taxrule/adapter/http/request"
	"github.com/alfredokang/app-notalivre-backend/internal/modules/taxrule/adapter/http/response"
	"github.com/alfredokang/app-notalivre-backend/internal/modules/taxrule/application/usecase"
	"github.com/alfredokang/app-notalivre-backend/internal/modules/taxrule/domain/entity"
	"github.com/alfredokang/app-notalivre-backend/pkg/decimal"
	"github.com/alfredokang/app-notalivre-backend/pkg/nfe"
	"github.com/alfredokang/app-notalivre-backend/pkg/tax"
)

func toRules(r request.Rules) tax.Profile {
	p := tax.Profile{
		CFOPInternal: r.CFOPInternal, CFOPInterstate: r.CFOPInterstate, ExcludeICMSFromPISBase: r.ExcludeICMSFromPISBase,
		ICMS: tax.ICMSRule{Code: r.ICMS.Code, Rate: r.ICMS.Rate, BaseReduction: r.ICMS.BaseReduction,
			FCPRate: r.ICMS.FCPRate, SimplesCreditRate: r.ICMS.SimplesCreditRate, SpecificRate: r.ICMS.SpecificRate},
		PIS:    tax.PISCOFINSRule{CST: r.PIS.CST, Rate: r.PIS.Rate},
		COFINS: tax.PISCOFINSRule{CST: r.COFINS.CST, Rate: r.COFINS.Rate},
	}
	if r.IPI != nil {
		p.IPI = &tax.IPIRule{CST: r.IPI.CST, Rate: r.IPI.Rate, LegalCode: r.IPI.LegalCode}
	}
	if r.IBSCBS != nil {
		p.IBSCBS = &tax.IBSCBSRule{CST: r.IBSCBS.CST, ClassTrib: r.IBSCBS.ClassTrib,
			RateReduction: r.IBSCBS.RateReduction, DeferralRate: r.IBSCBS.DeferralRate, NoTax: r.IBSCBS.NoTax}
		if m := r.IBSCBS.Monophasic; m != nil {
			p.IBSCBS.Monophasic = &tax.MonophasicRule{IBSRate: m.IBSRate, CBSRate: m.CBSRate, RetentionIBSRate: m.RetentionIBSRate,
				RetentionCBSRate: m.RetentionCBSRate, ChargedBefore: m.ChargedBefore}
		}
		if c := r.IBSCBS.PresumedCredit; c != nil {
			p.IBSCBS.PresumedCredit = &tax.PresumedCreditRule{Code: c.Code, IBSRate: c.IBSRate, CBSRate: c.CBSRate, Suspensive: c.Suspensive}
		}
	}
	if r.IS != nil {
		p.IS = &tax.ISRule{CST: r.IS.CST, ClassTrib: r.IS.ClassTrib, Rate: r.IS.Rate,
			SpecificRate: r.IS.SpecificRate, Unit: r.IS.Unit, NoTax: r.IS.NoTax}
	}
	return p
}

func fromRules(p tax.Profile) request.Rules {
	r := request.Rules{
		CFOPInternal: p.CFOPInternal, CFOPInterstate: p.CFOPInterstate, ExcludeICMSFromPISBase: p.ExcludeICMSFromPISBase,
		ICMS: request.ICMS{Code: p.ICMS.Code, Rate: p.ICMS.Rate, BaseReduction: p.ICMS.BaseReduction,
			FCPRate: p.ICMS.FCPRate, SimplesCreditRate: p.ICMS.SimplesCreditRate, SpecificRate: p.ICMS.SpecificRate},
		PIS:    request.PIS{CST: p.PIS.CST, Rate: p.PIS.Rate},
		COFINS: request.PIS{CST: p.COFINS.CST, Rate: p.COFINS.Rate},
	}
	if p.IPI != nil {
		r.IPI = &request.IPI{CST: p.IPI.CST, Rate: p.IPI.Rate, LegalCode: p.IPI.LegalCode}
	}
	if p.IBSCBS != nil {
		r.IBSCBS = &request.IBSCBS{CST: p.IBSCBS.CST, ClassTrib: p.IBSCBS.ClassTrib,
			RateReduction: p.IBSCBS.RateReduction, DeferralRate: p.IBSCBS.DeferralRate, NoTax: p.IBSCBS.NoTax}
		if m := p.IBSCBS.Monophasic; m != nil {
			r.IBSCBS.Monophasic = &request.Monophasic{IBSRate: m.IBSRate, CBSRate: m.CBSRate, RetentionIBSRate: m.RetentionIBSRate,
				RetentionCBSRate: m.RetentionCBSRate, ChargedBefore: m.ChargedBefore}
		}
		if c := p.IBSCBS.PresumedCredit; c != nil {
			r.IBSCBS.PresumedCredit = &request.PresumedCredit{Code: c.Code, IBSRate: c.IBSRate, CBSRate: c.CBSRate, Suspensive: c.Suspensive}
		}
	}
	if p.IS != nil {
		r.IS = &request.IS{CST: p.IS.CST, ClassTrib: p.IS.ClassTrib, Rate: p.IS.Rate,
			SpecificRate: p.IS.SpecificRate, Unit: p.IS.Unit, NoTax: p.IS.NoTax}
	}
	return r
}

func toProfileResponse(p *entity.Profile) response.Profile {
	return response.Profile{Code: p.Code, Name: p.Name, Rules: fromRules(p.Rules), UpdatedAt: p.UpdatedAt}
}

func toRateResponse(r *entity.Rate) response.Rate {
	out := response.Rate{ID: r.ID, Kind: string(r.Kind), UF: r.UF, CityCode: r.CityCode, Value: r.Value,
		ValidFrom: r.ValidFrom.Format("2006-01-02"), Source: r.Source}
	if r.ValidTo != nil {
		s := r.ValidTo.Format("2006-01-02")
		out.ValidTo = &s
	}
	return out
}

func toPhaseResponse(p *entity.Phase) response.Phase {
	out := response.Phase{ID: p.ID, ValidFrom: p.ValidFrom.Format("2006-01-02"), ICMSReduction: p.ICMSReduction,
		PISCOFINSExtinct: p.PISCOFINSExtinct, SelectiveTax: p.SelectiveTax, Source: p.Source}
	if p.ValidTo != nil {
		s := p.ValidTo.Format("2006-01-02")
		out.ValidTo = &s
	}
	return out
}

func flattenIS(g *nfe.IS) *response.IS {
	if g == nil {
		return nil
	}
	return &response.IS{CST: g.CSTIS, ClassTrib: g.CClassTribIS, Base: g.VBCIS, Rate: g.PIS,
		SpecificRate: g.AdRemIS, Unit: g.UTrib, Quantity: g.QTrib, Value: g.VIS}
}

func ptr(v decimal.Fixed) *decimal.Fixed { return &v }

// flattenICMS transforma o grupo do CST num formato único, para a API não obrigar quem
// consome a conhecer os nove grupos do leiaute.
func flattenICMS(i *nfe.ICMS) *response.Tax {
	switch {
	case i == nil:
		return nil
	case i.ICMS00 != nil:
		return &response.Tax{Code: i.ICMS00.CST, Base: ptr(i.ICMS00.VBC), Rate: ptr(i.ICMS00.PICMS), Value: ptr(i.ICMS00.VICMS)}
	case i.ICMS20 != nil:
		return &response.Tax{Code: i.ICMS20.CST, Base: ptr(i.ICMS20.VBC), Rate: ptr(i.ICMS20.PICMS), Value: ptr(i.ICMS20.VICMS)}
	case i.ICMS40 != nil:
		return &response.Tax{Code: i.ICMS40.CST}
	case i.ICMS60 != nil:
		return &response.Tax{Code: i.ICMS60.CST}
	case i.ICMS02 != nil:
		return &response.Tax{Code: i.ICMS02.CST, Base: i.ICMS02.QBCMono, Rate: ptr(i.ICMS02.AdRemICMS), Value: ptr(i.ICMS02.VICMSMono)}
	case i.ICMS61 != nil:
		return &response.Tax{Code: i.ICMS61.CST, Base: i.ICMS61.QBCMonoRet, Rate: ptr(i.ICMS61.AdRemICMSRet), Value: ptr(i.ICMS61.VICMSMonoRet)}
	case i.ICMS90 != nil:
		return &response.Tax{Code: i.ICMS90.CST, Base: i.ICMS90.VBC, Rate: i.ICMS90.PICMS, Value: i.ICMS90.VICMS}
	case i.ICMSSN101 != nil:
		return &response.Tax{Code: i.ICMSSN101.CSOSN, Rate: ptr(i.ICMSSN101.PCredSN), Value: ptr(i.ICMSSN101.VCredICMSSN)}
	case i.ICMSSN102 != nil:
		return &response.Tax{Code: i.ICMSSN102.CSOSN}
	case i.ICMSSN500 != nil:
		return &response.Tax{Code: i.ICMSSN500.CSOSN}
	case i.ICMSSN900 != nil:
		return &response.Tax{Code: i.ICMSSN900.CSOSN, Base: i.ICMSSN900.VBC, Rate: i.ICMSSN900.PICMS, Value: i.ICMSSN900.VICMS}
	}
	return nil
}

func flattenPIS(p *nfe.PIS) *response.Tax {
	switch {
	case p == nil:
		return nil
	case p.PISAliq != nil:
		g := p.PISAliq
		return &response.Tax{Code: g.CST, Base: ptr(g.VBC), Rate: ptr(g.PPIS), Value: ptr(g.VPIS)}
	case p.PISOutr != nil:
		g := p.PISOutr
		return &response.Tax{Code: g.CST, Base: ptr(g.VBC), Rate: ptr(g.PPIS), Value: ptr(g.VPIS)}
	case p.PISNT != nil:
		return &response.Tax{Code: p.PISNT.CST}
	}
	return nil
}

func flattenCOFINS(c *nfe.COFINS) *response.Tax {
	switch {
	case c == nil:
		return nil
	case c.COFINSAliq != nil:
		g := c.COFINSAliq
		return &response.Tax{Code: g.CST, Base: ptr(g.VBC), Rate: ptr(g.PCOFINS), Value: ptr(g.VCOFINS)}
	case c.COFINSOutr != nil:
		g := c.COFINSOutr
		return &response.Tax{Code: g.CST, Base: ptr(g.VBC), Rate: ptr(g.PCOFINS), Value: ptr(g.VCOFINS)}
	case c.COFINSNT != nil:
		return &response.Tax{Code: c.COFINSNT.CST}
	}
	return nil
}

func flattenIPI(i *nfe.IPI) *response.Tax {
	switch {
	case i == nil:
		return nil
	case i.IPITrib != nil:
		g := i.IPITrib
		return &response.Tax{Code: g.CST, Base: ptr(g.VBC), Rate: ptr(g.PIPI), Value: ptr(g.VIPI)}
	case i.IPINT != nil:
		return &response.Tax{Code: i.IPINT.CST}
	}
	return nil
}

func flattenIBSCBS(g *nfe.IBSCBS) *response.IBSCBS {
	if g == nil {
		return nil
	}
	out := &response.IBSCBS{CST: g.CST, ClassTrib: g.CClassTrib}
	if c := g.GIBSCBS; c != nil {
		eff := func(p decimal.Fixed, red *nfe.GRed) *decimal.Fixed {
			if red != nil {
				return ptr(red.PAliqEfet)
			}
			return ptr(p)
		}
		out.Base = ptr(c.VBC)
		out.IBSUF = &response.Tax{Rate: eff(c.GIBSUF.PIBSUF, c.GIBSUF.GRed), Value: ptr(c.GIBSUF.VIBSUF)}
		out.IBSMun = &response.Tax{Rate: eff(c.GIBSMun.PIBSMun, c.GIBSMun.GRed), Value: ptr(c.GIBSMun.VIBSMun)}
		out.CBS = &response.Tax{Rate: eff(c.GCBS.PCBS, c.GCBS.GRed), Value: ptr(c.GCBS.VCBS)}
		out.IBS = ptr(c.VIBS)
	}
	if m := g.GIBSCBSMono; m != nil {
		out.Monophasic = &response.Monophasic{IBS: ptr(m.VTotIBSMonoItem), CBS: ptr(m.VTotCBSMonoItem)}
		if r := m.GIBSMonoAdRem.GMonoRet; r != nil {
			out.Monophasic.IBSChargedBefore = ptr(r.VIBSMonoRet)
		}
		if r := m.GCBSMonoAdRem.GMonoRet; r != nil {
			out.Monophasic.CBSChargedBefore = ptr(r.VCBSMonoRet)
		}
	}
	if c := g.GCredPresOper; c != nil {
		out.PresumedCredit = &response.PresumedCredit{Code: c.CCredPres, Base: c.VBCCredPres}
		val := func(p *nfe.GCredPres) *decimal.Fixed {
			if p == nil {
				return nil
			}
			if p.VCredPres != nil {
				return p.VCredPres
			}
			return p.VCredPresCondSus
		}
		out.PresumedCredit.IBS, out.PresumedCredit.CBS = val(c.GIBSCredPres), val(c.GCBSCredPres)
		out.PresumedCredit.Suspensive = (c.GIBSCredPres != nil && c.GIBSCredPres.VCredPresCondSus != nil) ||
			(c.GCBSCredPres != nil && c.GCBSCredPres.VCredPresCondSus != nil)
	}
	return out
}

func toSimulationResponse(r usecase.SimulationResult) response.Simulation {
	ph := r.Rates.Phase
	out := response.Simulation{Rates: response.Rates{CBS: r.Rates.CBS, IBSUF: r.Rates.IBSUF, IBSMun: r.Rates.IBSMun,
		ICMSReduction: ph.ICMSReduction, PISCOFINSExtinct: ph.PISCOFINSExtinct, SelectiveTax: ph.SelectiveTax}}
	for _, it := range r.Items {
		im := it.Imposto
		out.Items = append(out.Items, response.Item{CFOP: it.CFOP, VProd: it.VProd, ICMS: flattenICMS(im.ICMS),
			PIS: flattenPIS(im.PIS), COFINS: flattenCOFINS(im.COFINS), IPI: flattenIPI(im.IPI), IS: flattenIS(im.IS), IBSCBS: flattenIBSCBS(im.IBSCBS)})
	}
	t := r.Total.ICMSTot
	out.Totals = response.Totals{VProd: t.VProd, VDesc: t.VDesc, VICMS: t.VICMS, VIPI: t.VIPI, VPIS: t.VPIS,
		VCOFINS: t.VCOFINS, VNF: t.VNF, VNFTot: r.Total.VNFTot}
	if g := r.Total.IBSCBSTot; g != nil {
		out.Totals.VIBS, out.Totals.VCBS = ptr(g.GIBS.VIBS), ptr(g.GCBS.VCBS)
	}
	if r.Total.ISTot != nil {
		out.Totals.VIS = ptr(r.Total.ISTot.VIS)
	}
	return out
}
