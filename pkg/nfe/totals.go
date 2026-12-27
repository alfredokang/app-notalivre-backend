package nfe

import "github.com/alfredokang/app-notalivre-backend/pkg/decimal"

// ComputeTotals soma os itens já calculados e devolve o grupo total.
//
// O total é a soma dos itens arredondados, nunca o arredondamento da soma (Constituição,
// Art. 5.3): é assim que a SEFAZ confere, e a diferença de um centavo é rejeição.
//
// O vNF segue a fórmula do manual para os tributos atuais. IBS e CBS NÃO entram no vNF em
// 2026: neste ano eles são destacados para teste e compensados com PIS/COFINS. O vNFTot
// (com IBS, CBS e IS) só é preenchido quando includeNFTot é verdadeiro — ele é opcional, e
// a regra de quando passa a ser exigido ainda vai sair em nota técnica.
func ComputeTotals(items []Det, includeNFTot bool) (Total, error) {
	var t ICMSTot
	var ibs ibsAcc
	var vIS, vTotTrib Dec
	hasIS := false

	add := func(dst *Dec, v *Dec) error {
		if v == nil {
			return nil
		}
		sum, err := dst.Add(*v)
		if err != nil {
			return err
		}
		*dst = sum
		return nil
	}

	for i := range items {
		it := &items[i]
		p := it.Prod
		if p.IndTot == 1 {
			v := p.VProd
			if err := add(&t.VProd, &v); err != nil {
				return Total{}, err
			}
		}
		for _, pair := range [][2]*Dec{{&t.VFrete, p.VFrete}, {&t.VSeg, p.VSeg}, {&t.VDesc, p.VDesc}, {&t.VOutro, p.VOutro}} {
			if err := add(pair[0], pair[1]); err != nil {
				return Total{}, err
			}
		}
		im := it.Imposto
		if err := add(&vTotTrib, im.VTotTrib); err != nil {
			return Total{}, err
		}
		if err := sumICMS(&t, im.ICMS, add); err != nil {
			return Total{}, err
		}
		if im.IPI != nil && im.IPI.IPITrib != nil {
			v := im.IPI.IPITrib.VIPI
			if err := add(&t.VIPI, &v); err != nil {
				return Total{}, err
			}
		}
		if v := pisValue(im.PIS); v != nil {
			if err := add(&t.VPIS, v); err != nil {
				return Total{}, err
			}
		}
		if v := cofinsValue(im.COFINS); v != nil {
			if err := add(&t.VCOFINS, v); err != nil {
				return Total{}, err
			}
		}
		if d := im.ICMSUFDest; d != nil {
			for _, pair := range []struct {
				dst **Dec
				v   *Dec
			}{{&t.VFCPUFDest, d.VFCPUFDest}, {&t.VICMSUFDest, &d.VICMSUFDest}, {&t.VICMSUFRemet, &d.VICMSUFRemet}} {
				if *pair.dst == nil {
					*pair.dst = &Dec{}
				}
				if err := add(*pair.dst, pair.v); err != nil {
					return Total{}, err
				}
			}
		}
		if im.IS != nil {
			hasIS = true
			if err := add(&vIS, im.IS.VIS); err != nil {
				return Total{}, err
			}
		}
		if err := ibs.add(im.IBSCBS); err != nil {
			return Total{}, err
		}
	}

	// vNF = vProd − vDesc + vST + vFCPST + vFrete + vSeg + vOutro + vII + vIPI + vIPIDevol
	vNF := t.VProd
	var err error
	if vNF, err = vNF.Sub(t.VDesc); err != nil {
		return Total{}, err
	}
	for _, v := range []Dec{t.VST, t.VFCPST, t.VFrete, t.VSeg, t.VOutro, t.VII, t.VIPI, t.VIPIDevol} {
		if vNF, err = vNF.Add(v); err != nil {
			return Total{}, err
		}
	}
	t.VNF = vNF
	if !vTotTrib.IsZero() {
		t.VTotTrib = &vTotTrib
	}

	total := Total{ICMSTot: normalize(t)}
	if hasIS {
		total.ISTot = &ISTot{VIS: money(vIS)}
	}
	if ibs.present {
		total.IBSCBSTot = ibs.total()
	}
	if includeNFTot {
		nfTot := total.ICMSTot.VNF
		// O monofásico entra pelo total do item (padrão + retenção), como o IBS/CBS regular.
		for _, v := range []Dec{vIS, ibs.vIBS, ibs.vCBS, ibs.totMonoIBS, ibs.totMonoCBS} {
			if nfTot, err = nfTot.Add(v); err != nil {
				return Total{}, err
			}
		}
		nfTot = money(nfTot)
		total.VNFTot = &nfTot
	}
	return total, nil
}

func sumICMS(t *ICMSTot, icms *ICMS, add func(*Dec, *Dec) error) error {
	if icms == nil {
		return nil
	}
	type pair struct{ dst, v *Dec }
	var pairs []pair
	switch {
	case icms.ICMS00 != nil:
		g := icms.ICMS00
		pairs = []pair{{&t.VBC, &g.VBC}, {&t.VICMS, &g.VICMS}, {&t.VFCP, g.VFCP}}
	case icms.ICMS20 != nil:
		g := icms.ICMS20
		pairs = []pair{{&t.VBC, &g.VBC}, {&t.VICMS, &g.VICMS}, {&t.VFCP, g.VFCP}, {&t.VICMSDeson, g.VICMSDeson}}
	case icms.ICMS40 != nil:
		pairs = []pair{{&t.VICMSDeson, icms.ICMS40.VICMSDeson}}
	case icms.ICMS90 != nil:
		pairs = []pair{{&t.VBC, icms.ICMS90.VBC}, {&t.VICMS, icms.ICMS90.VICMS}}
	case icms.ICMSSN900 != nil:
		pairs = []pair{{&t.VBC, icms.ICMSSN900.VBC}, {&t.VICMS, icms.ICMSSN900.VICMS}}
	case icms.ICMS02 != nil:
		g := icms.ICMS02
		return addMono(&t.QBCMono, &t.VICMSMono, g.QBCMono, g.VICMSMono, add)
	case icms.ICMS61 != nil:
		g := icms.ICMS61
		return addMono(&t.QBCMonoRet, &t.VICMSMonoRet, g.QBCMonoRet, g.VICMSMonoRet, add)
	}
	for _, p := range pairs {
		if err := add(p.dst, p.v); err != nil {
			return err
		}
	}
	return nil
}

// addMono soma a quantidade e o valor do ICMS monofásico, criando os totais na primeira vez.
func addMono(qDst, vDst **Dec, q *Dec, v Dec, add func(*Dec, *Dec) error) error {
	if *vDst == nil {
		*vDst = &Dec{}
	}
	if err := add(*vDst, &v); err != nil {
		return err
	}
	if q != nil {
		if *qDst == nil {
			*qDst = &Dec{}
		}
		return add(*qDst, q)
	}
	return nil
}

func pisValue(p *PIS) *Dec {
	switch {
	case p == nil:
		return nil
	case p.PISAliq != nil:
		return &p.PISAliq.VPIS
	case p.PISOutr != nil:
		return &p.PISOutr.VPIS
	}
	return nil
}

func cofinsValue(c *COFINS) *Dec {
	switch {
	case c == nil:
		return nil
	case c.COFINSAliq != nil:
		return &c.COFINSAliq.VCOFINS
	case c.COFINSOutr != nil:
		return &c.COFINSOutr.VCOFINS
	}
	return nil
}

// money leva a soma às 2 casas do leiaute. Soma de valores de 2 casas já tem 2 casas; isto
// só fixa a escala do zero ("0.00") para o XML ficar uniforme.
func money(v Dec) Dec {
	out, _ := v.Rescale(2, decimal.HalfUp)
	return out
}

func normalize(t ICMSTot) ICMSTot {
	for _, f := range []*Dec{&t.VBC, &t.VICMS, &t.VICMSDeson, &t.VFCP, &t.VBCST, &t.VST, &t.VFCPST,
		&t.VFCPSTRet, &t.VProd, &t.VFrete, &t.VSeg, &t.VDesc, &t.VII, &t.VIPI, &t.VIPIDevol,
		&t.VPIS, &t.VCOFINS, &t.VOutro, &t.VNF} {
		*f = money(*f)
	}
	for _, f := range []*Dec{t.QBCMono, t.QBCMonoReten, t.QBCMonoRet} {
		if f != nil {
			*f, _ = f.Rescale(2, decimal.HalfUp) // qBCMono do ICMS: 2 casas no leiaute
		}
	}
	for _, f := range []*Dec{t.VFCPUFDest, t.VICMSUFDest, t.VICMSUFRemet, t.VTotTrib, t.VICMSMono, t.VICMSMonoReten, t.VICMSMonoRet} {
		if f != nil {
			*f = money(*f)
		}
	}
	return t
}

type ibsAcc struct {
	present                                      bool
	vBC, vIBSUF, vIBSMun, vIBS, vCBS             Dec
	difUF, difMun, difCBS, devUF, devMun, devCBS Dec
	// Crédito presumido: o normal e o sob condição suspensiva, de cada tributo.
	credIBS, credIBSSus, credCBS, credCBSSus Dec
	// Monofásico.
	hasMono                                bool
	monoIBS, monoCBS, retenIBS, retenCBS   Dec
	retIBS, retCBS, totMonoIBS, totMonoCBS Dec
}

func (a *ibsAcc) add(g *IBSCBS) error {
	if g == nil {
		return nil
	}
	a.present = true
	if err := a.addCredPres(g.GCredPresOper); err != nil {
		return err
	}
	if err := a.addMono(g.GIBSCBSMono); err != nil {
		return err
	}
	if g.GIBSCBS == nil {
		return nil
	}
	c := g.GIBSCBS
	pairs := []struct{ dst, v *Dec }{
		{&a.vBC, &c.VBC}, {&a.vIBSUF, &c.GIBSUF.VIBSUF}, {&a.vIBSMun, &c.GIBSMun.VIBSMun},
		{&a.vIBS, &c.VIBS}, {&a.vCBS, &c.GCBS.VCBS},
	}
	if d := c.GIBSUF.GDif; d != nil {
		pairs = append(pairs, struct{ dst, v *Dec }{&a.difUF, &d.VDif})
	}
	if d := c.GIBSMun.GDif; d != nil {
		pairs = append(pairs, struct{ dst, v *Dec }{&a.difMun, &d.VDif})
	}
	if d := c.GCBS.GDif; d != nil {
		pairs = append(pairs, struct{ dst, v *Dec }{&a.difCBS, &d.VDif})
	}
	if d := c.GIBSUF.GDevTrib; d != nil {
		pairs = append(pairs, struct{ dst, v *Dec }{&a.devUF, &d.VDevTrib})
	}
	if d := c.GIBSMun.GDevTrib; d != nil {
		pairs = append(pairs, struct{ dst, v *Dec }{&a.devMun, &d.VDevTrib})
	}
	if d := c.GCBS.GDevTrib; d != nil {
		pairs = append(pairs, struct{ dst, v *Dec }{&a.devCBS, &d.VDevTrib})
	}
	for _, p := range pairs {
		sum, err := p.dst.Add(*p.v)
		if err != nil {
			return err
		}
		*p.dst = sum
	}
	return nil
}

// sumInto soma cada par (destino, valor), ignorando valor nil.
func sumInto(pairs ...[2]*Dec) error {
	for _, p := range pairs {
		if p[1] == nil {
			continue
		}
		sum, err := p[0].Add(*p[1])
		if err != nil {
			return err
		}
		*p[0] = sum
	}
	return nil
}

func (a *ibsAcc) addCredPres(c *GCredPresOper) error {
	if c == nil {
		return nil
	}
	var pairs [][2]*Dec
	if g := c.GIBSCredPres; g != nil {
		pairs = append(pairs, [2]*Dec{&a.credIBS, g.VCredPres}, [2]*Dec{&a.credIBSSus, g.VCredPresCondSus})
	}
	if g := c.GCBSCredPres; g != nil {
		pairs = append(pairs, [2]*Dec{&a.credCBS, g.VCredPres}, [2]*Dec{&a.credCBSSus, g.VCredPresCondSus})
	}
	return sumInto(pairs...)
}

func (a *ibsAcc) addMono(m *GIBSCBSMono) error {
	if m == nil {
		return nil
	}
	a.hasMono = true
	pairs := [][2]*Dec{{&a.totMonoIBS, &m.VTotIBSMonoItem}, {&a.totMonoCBS, &m.VTotCBSMonoItem}}
	if g := m.GIBSMonoAdRem; g != nil {
		if g.GMonoPadrao != nil {
			pairs = append(pairs, [2]*Dec{&a.monoIBS, &g.GMonoPadrao.VIBSMono})
		}
		if g.GMonoReten != nil {
			pairs = append(pairs, [2]*Dec{&a.retenIBS, &g.GMonoReten.VIBSMonoReten})
		}
		if g.GMonoRet != nil {
			pairs = append(pairs, [2]*Dec{&a.retIBS, &g.GMonoRet.VIBSMonoRet})
		}
	}
	if g := m.GCBSMonoAdRem; g != nil {
		if g.GMonoPadrao != nil {
			pairs = append(pairs, [2]*Dec{&a.monoCBS, &g.GMonoPadrao.VCBSMono})
		}
		if g.GMonoReten != nil {
			pairs = append(pairs, [2]*Dec{&a.retenCBS, &g.GMonoReten.VCBSMonoReten})
		}
		if g.GMonoRet != nil {
			pairs = append(pairs, [2]*Dec{&a.retCBS, &g.GMonoRet.VCBSMonoRet})
		}
	}
	return sumInto(pairs...)
}

func (a *ibsAcc) total() *IBSCBSTot {
	t := &IBSCBSTot{
		VBCIBSCBS: money(a.vBC),
		GIBS: &GIBSTot{
			GIBSUF:           GIBSUFTot{VDif: money(a.difUF), VDevTrib: money(a.devUF), VIBSUF: money(a.vIBSUF)},
			GIBSMun:          GIBSMunTot{VDif: money(a.difMun), VDevTrib: money(a.devMun), VIBSMun: money(a.vIBSMun)},
			VIBS:             money(a.vIBS),
			VCredPres:        money(a.credIBS),
			VCredPresCondSus: money(a.credIBSSus),
		},
		GCBS: &GCBSTot{VDif: money(a.difCBS), VDevTrib: money(a.devCBS), VCBS: money(a.vCBS),
			VCredPres: money(a.credCBS), VCredPresCondSus: money(a.credCBSSus)},
	}
	if a.hasMono {
		t.GMono = &GMonoTot{VIBSMono: money(a.monoIBS), VCBSMono: money(a.monoCBS),
			VIBSMonoReten: money(a.retenIBS), VCBSMonoReten: money(a.retenCBS),
			VIBSMonoRet: money(a.retIBS), VCBSMonoRet: money(a.retCBS)}
	}
	return t
}
